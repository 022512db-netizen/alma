import Foundation
import Network

/// Local MCP (Model Context Protocol) server — Codex parity for the
/// "wrap Alma CUA as an MCP tool" feature. Exposes Alma's computer-use
/// verbs over loopback HTTP so other LLM harnesses (Codex, Claude
/// Desktop, Cursor, etc.) can call them as MCP tools without needing to
/// speak our private unix-socket protocol.
///
/// **Scope of v1 (this file, 2026-04-23):**
/// - Loopback HTTP on 127.0.0.1 with an ephemeral or caller-chosen port.
/// - MCP methods: `initialize`, `tools/list`, `tools/call`,
///   `notifications/initialized`. Other MCP methods (prompts/*,
///   resources/*) return method-not-found.
/// - Auth: static bearer token written to a 0600 file (default
///   `~/.alma/cu/mcp-token`). Every request must send
///   `Authorization: Bearer <token>` or gets 401.
/// - Tool registry: a curated subset of Daemon verbs — ping, apps,
///   list_apps, windows, snap, get_app_state, click, type_text,
///   press_key, scroll, shot, open_url, intent, raise, pip_open,
///   pip_close, pip_status.
///
/// **Deferred to v2** (documented in the project memory and TODO
/// comments below):
/// - OAuth 2.1 + PKCE (S256) authorisation server at
///   `/.well-known/oauth-authorization-server`.
/// - `SecCodeCopyGuestWithAttributes(auditToken:)` peer verification
///   against a bundle-id whitelist.
/// - Server-Sent-Events / streaming tool results.
/// - `prompts/*` and `resources/*` method surface.
///
/// Thread model: NWListener and all NWConnections run on
/// `MCPServer.queue`. Tool calls dispatch synchronously into
/// `Daemon.dispatch(_:)`, which has its own internal main-thread
/// trampolines for AppKit work. The server holds a strong reference to
/// the `Daemon` so its lifetime is bounded by the process.
final class MCPServer {
    static let shared = MCPServer()

    private let queue = DispatchQueue(label: "com.yetone.alma.cu.mcp", qos: .userInitiated)
    private var listener: NWListener?
    private weak var daemon: Daemon?
    private var bearerToken: String = ""
    private var tokenPath: String = ""
    private var boundPort: UInt16 = 0
    private var connections: [ObjectIdentifier: NWConnection] = [:]

    private init() {}

    /// Start the MCP server. Idempotent: a second call with the same
    /// daemon returns the existing endpoint rather than re-binding.
    /// Throws if the port is taken or the token file can't be written.
    @discardableResult
    func start(daemon: Daemon, port: UInt16?, tokenFilePath: String?) throws -> [String: Any?] {
        if listener != nil {
            return statusSnapshot()
        }
        self.daemon = daemon

        // Token: 32 random bytes, hex encoded. Same strength as GitHub PATs.
        self.bearerToken = MCPServer.generateToken()
        self.tokenPath = tokenFilePath ?? MCPServer.defaultTokenPath()
        try MCPServer.writeTokenFile(path: tokenPath, token: bearerToken)

        let params = NWParameters.tcp
        // Restrict to loopback — we never want MCP on the LAN. Even if a
        // caller asks for 0.0.0.0 we refuse. This matches Codex's
        // `allowLoopbackHTTPForAuthorizationServer` posture.
        params.requiredInterfaceType = .loopback
        let portArg: NWEndpoint.Port = port.flatMap { NWEndpoint.Port(rawValue: $0) } ?? .any
        let l = try NWListener(using: params, on: portArg)
        self.listener = l

        l.newConnectionHandler = { [weak self] conn in
            self?.accept(conn)
        }
        l.stateUpdateHandler = { [weak self] state in
            switch state {
            case .ready:
                if let p = l.port?.rawValue {
                    self?.boundPort = p
                    FileHandle.standardError.write(Data(
                        "[alma-cu] MCP server listening on 127.0.0.1:\(p)\n".utf8
                    ))
                }
            case .failed(let err):
                FileHandle.standardError.write(Data(
                    "[alma-cu] MCP listener failed: \(err)\n".utf8
                ))
                self?.listener = nil
            default: break
            }
        }
        l.start(queue: queue)

        // Block briefly until the listener reaches .ready so the caller's
        // response carries the real bound port (NWListener.start is async).
        let deadline = Date().addingTimeInterval(2.0)
        while boundPort == 0, Date() < deadline {
            Thread.sleep(forTimeInterval: 0.01)
        }
        if boundPort == 0 {
            listener?.cancel()
            listener = nil
            throw CUError.internalError("MCP listener failed to bind within 2s")
        }

        return statusSnapshot()
    }

    /// Stop the server. Drops all open connections. Idempotent.
    func stop() {
        queue.sync {
            for (_, c) in connections { c.cancel() }
            connections.removeAll()
        }
        listener?.cancel()
        listener = nil
        boundPort = 0
    }

    func statusSnapshot() -> [String: Any?] {
        return [
            "running": listener != nil,
            "port": Int(boundPort),
            "url": boundPort == 0 ? nil : "http://127.0.0.1:\(boundPort)/mcp",
            "token_path": tokenPath.isEmpty ? nil : tokenPath,
            "tool_count": MCPServer.tools.count,
        ]
    }

    // MARK: - Connection lifecycle

    private func accept(_ conn: NWConnection) {
        let key = ObjectIdentifier(conn)
        connections[key] = conn
        conn.stateUpdateHandler = { [weak self] state in
            switch state {
            case .failed, .cancelled:
                self?.connections.removeValue(forKey: key)
            default: break
            }
        }
        conn.start(queue: queue)
        readRequest(conn)
    }

    /// Parse a single HTTP/1.1 request, answer it, close.
    /// v1 does NOT implement keep-alive — MCP clients reconnect per call
    /// in practice and it spares us the request-pipelining complexity.
    private func readRequest(_ conn: NWConnection, accumulated: Data = Data()) {
        conn.receive(minimumIncompleteLength: 1, maximumLength: 65536) { [weak self] data, _, isComplete, error in
            guard let self = self else { return }
            if let error = error {
                FileHandle.standardError.write(Data("[alma-cu] MCP recv err: \(error)\n".utf8))
                conn.cancel(); return
            }
            var buf = accumulated
            if let d = data { buf.append(d) }

            // Look for end of headers.
            guard let headerEnd = buf.range(of: Data("\r\n\r\n".utf8)) else {
                if isComplete { conn.cancel(); return }
                self.readRequest(conn, accumulated: buf)
                return
            }
            let headerBytes = buf.subdata(in: 0..<headerEnd.lowerBound)
            guard let header = String(data: headerBytes, encoding: .utf8) else {
                self.sendError(conn, status: 400, body: "Bad headers"); return
            }
            let (reqLine, headers) = MCPServer.parseHeaderBlock(header)
            let contentLength = headers["content-length"].flatMap { Int($0) } ?? 0
            let bodyStart = headerEnd.upperBound
            let haveBodyBytes = buf.count - bodyStart
            if haveBodyBytes < contentLength {
                if isComplete { conn.cancel(); return }
                self.readRequest(conn, accumulated: buf); return
            }
            let body = buf.subdata(in: bodyStart..<(bodyStart + contentLength))

            // Route.
            self.handleRequest(conn: conn, requestLine: reqLine, headers: headers, body: body)
        }
    }

    private static func parseHeaderBlock(_ block: String) -> (String, [String: String]) {
        let lines = block.split(separator: "\r\n", omittingEmptySubsequences: false)
        let reqLine = lines.first.map(String.init) ?? ""
        var headers: [String: String] = [:]
        for line in lines.dropFirst() {
            if let idx = line.firstIndex(of: ":") {
                let key = line[..<idx].trimmingCharacters(in: .whitespaces).lowercased()
                let val = line[line.index(after: idx)...].trimmingCharacters(in: .whitespaces)
                headers[key] = val
            }
        }
        return (reqLine, headers)
    }

    // MARK: - Routing

    private func handleRequest(conn: NWConnection, requestLine: String, headers: [String: String], body: Data) {
        let parts = requestLine.split(separator: " ", maxSplits: 2, omittingEmptySubsequences: true).map(String.init)
        guard parts.count >= 2 else {
            sendError(conn, status: 400, body: "Bad request line"); return
        }
        let method = parts[0]
        let path = parts[1]

        // Health + discovery endpoints need no auth so deployment tooling
        // can probe without a token.
        if method == "GET" && path == "/healthz" {
            sendJSON(conn, status: 200, body: ["ok": true, "server": "alma-cu-mcp", "version": "0.1"]); return
        }
        if method == "GET" && path == "/.well-known/oauth-authorization-server" {
            // v2 placeholder — returns 404 so clients that probe for
            // OAuth discovery fall back to bearer-token mode.
            sendError(conn, status: 404, body: "OAuth discovery not implemented in v1"); return
        }

        // Auth gate for everything else.
        guard let authz = headers["authorization"],
              authz.hasPrefix("Bearer "),
              String(authz.dropFirst("Bearer ".count)) == bearerToken
        else {
            sendError(conn, status: 401, body: "Invalid or missing bearer token"); return
        }

        guard method == "POST" && path == "/mcp" else {
            sendError(conn, status: 404, body: "Not found"); return
        }
        guard !body.isEmpty else {
            sendError(conn, status: 400, body: "Empty body"); return
        }

        // Parse JSON-RPC 2.0 request.
        let obj: Any
        do { obj = try JSONSerialization.jsonObject(with: body, options: []) }
        catch {
            sendJSONRPCError(conn, id: nil, code: -32700, message: "Parse error: \(error.localizedDescription)"); return
        }
        guard let dict = obj as? [String: Any] else {
            sendJSONRPCError(conn, id: nil, code: -32600, message: "Invalid request"); return
        }
        let rpcId = dict["id"] // may be number, string, or absent (notification)
        guard let methodName = dict["method"] as? String else {
            sendJSONRPCError(conn, id: rpcId, code: -32600, message: "Missing method"); return
        }
        let params = dict["params"] as? [String: Any] ?? [:]

        do {
            let result = try self.dispatchMCP(method: methodName, params: params)
            if rpcId == nil && methodName.hasPrefix("notifications/") {
                // Notifications don't get a response body per JSON-RPC 2.0.
                sendEmptyOK(conn); return
            }
            sendJSONRPCResult(conn, id: rpcId, result: result)
        } catch let e as MCPError {
            sendJSONRPCError(conn, id: rpcId, code: e.code, message: e.message)
        } catch let e as CUError {
            // Map our own daemon errors into JSON-RPC errors.
            sendJSONRPCError(conn, id: rpcId, code: -32000, message: e.localizedDescription)
        } catch {
            sendJSONRPCError(conn, id: rpcId, code: -32603, message: "Internal error: \(error.localizedDescription)")
        }
    }

    // MARK: - MCP methods

    private func dispatchMCP(method: String, params: [String: Any]) throws -> Any {
        switch method {
        case "initialize":
            // Return server capabilities + protocol version.
            // Per spec: "2024-11-05" is the stable MCP protocol version as
            // of this writing; clients negotiate down if they're older.
            return [
                "protocolVersion": "2024-11-05",
                "capabilities": [
                    "tools": ["listChanged": false],
                ],
                "serverInfo": [
                    "name": "alma-computer-use",
                    "version": "0.1",
                ],
            ]

        case "notifications/initialized":
            // Client signals it's done with initialization handshake.
            return [:]

        case "tools/list":
            return ["tools": MCPServer.tools.map { $0.wireDescriptor() }]

        case "tools/call":
            guard let name = params["name"] as? String else {
                throw MCPError(code: -32602, message: "missing tool name")
            }
            let arguments = params["arguments"] as? [String: Any] ?? [:]
            return try callTool(name: name, arguments: arguments)

        case "prompts/list", "resources/list":
            // Not implemented in v1 — return an empty list rather than
            // method-not-found so clients that query these during setup
            // don't error out.
            if method == "prompts/list" { return ["prompts": []] }
            return ["resources": []]

        default:
            throw MCPError(code: -32601, message: "Method not found: \(method)")
        }
    }

    // MARK: - Tool call → Daemon

    /// Translate an MCP `tools/call` into our internal `Request` and
    /// dispatch through the Daemon's existing handler chain. The MCP
    /// result shape is `{ content: [{ type: "text", text: "…" }] }` —
    /// we JSON-encode the Daemon's reply into a text block. Tools that
    /// naturally return files (e.g. `shot`) include the file path in
    /// that text; the client is expected to read the file itself
    /// (same UX as Codex's `skyshotImageFiles`).
    private func callTool(name: String, arguments: [String: Any]) throws -> Any {
        guard let tool = MCPServer.tools.first(where: { $0.name == name }) else {
            throw MCPError(code: -32602, message: "Unknown tool: \(name)")
        }
        guard let daemon = self.daemon else {
            throw MCPError(code: -32000, message: "Daemon not attached")
        }

        // Wrap the plain-JSON arguments in our internal Request shape so
        // the existing handler chain (forbidden-target gate, arg coercion)
        // behaves identically to a unix-socket caller.
        let argsDict: [String: AnyCodable] = arguments.mapValues { AnyCodable($0) }
        let req = Request(id: "mcp-\(UUID().uuidString.prefix(8))", cmd: tool.daemonCmd, args: argsDict)

        let data: Any? = try daemon.dispatch(req)
        let wire: Any = data ?? [:]

        let jsonText: String
        do {
            let d = try JSONSerialization.data(withJSONObject: MCPServer.jsonSanitise(wire), options: [.prettyPrinted, .withoutEscapingSlashes])
            jsonText = String(data: d, encoding: .utf8) ?? "{}"
        } catch {
            jsonText = "{}"
        }

        return [
            "content": [
                [
                    "type": "text",
                    "text": jsonText,
                ],
            ],
            "isError": false,
        ]
    }

    /// Recursively convert `Any?`, `AnyCodable`, nested arrays, nested
    /// dicts and NSNull into values `JSONSerialization` accepts. The
    /// Daemon's handlers return rich Swift types (nested arrays of
    /// heterogeneous dicts) that aren't natively JSON-serialisable; this
    /// mirrors what the unix-socket path does via `JSONEncoder` +
    /// `AnyCodable` but without a round trip through Data.
    private static func jsonSanitise(_ value: Any) -> Any {
        if value is NSNull { return NSNull() }
        if let v = value as? AnyCodable {
            if let inner = v.value { return jsonSanitise(inner) }
            return NSNull()
        }
        if let arr = value as? [Any] { return arr.map { jsonSanitise($0) } }
        if let dict = value as? [String: Any?] {
            var out: [String: Any] = [:]
            for (k, v) in dict {
                if let v = v { out[k] = jsonSanitise(v) } else { out[k] = NSNull() }
            }
            return out
        }
        if let dict = value as? [String: Any] {
            var out: [String: Any] = [:]
            for (k, v) in dict { out[k] = jsonSanitise(v) }
            return out
        }
        return value
    }

    // MARK: - HTTP response helpers

    private func sendEmptyOK(_ conn: NWConnection) {
        send(conn, status: 200, contentType: "application/json", body: Data("{}".utf8))
    }

    private func sendJSON(_ conn: NWConnection, status: Int, body: Any) {
        let data = (try? JSONSerialization.data(withJSONObject: body, options: [])) ?? Data("{}".utf8)
        send(conn, status: status, contentType: "application/json", body: data)
    }

    private func sendError(_ conn: NWConnection, status: Int, body: String) {
        send(conn, status: status, contentType: "text/plain; charset=utf-8",
             body: Data((body + "\n").utf8))
    }

    private func sendJSONRPCResult(_ conn: NWConnection, id: Any?, result: Any) {
        var resp: [String: Any] = [
            "jsonrpc": "2.0",
            "result": MCPServer.jsonSanitise(result),
        ]
        if let id = id { resp["id"] = id } else { resp["id"] = NSNull() }
        sendJSON(conn, status: 200, body: resp)
    }

    private func sendJSONRPCError(_ conn: NWConnection, id: Any?, code: Int, message: String) {
        var resp: [String: Any] = [
            "jsonrpc": "2.0",
            "error": ["code": code, "message": message],
        ]
        if let id = id { resp["id"] = id } else { resp["id"] = NSNull() }
        sendJSON(conn, status: 200, body: resp)
    }

    private func send(_ conn: NWConnection, status: Int, contentType: String, body: Data) {
        let statusText: String = {
            switch status {
            case 200: return "OK"
            case 400: return "Bad Request"
            case 401: return "Unauthorized"
            case 404: return "Not Found"
            default: return "Error"
            }
        }()
        var head = ""
        head += "HTTP/1.1 \(status) \(statusText)\r\n"
        head += "Content-Type: \(contentType)\r\n"
        head += "Content-Length: \(body.count)\r\n"
        head += "Connection: close\r\n"
        head += "\r\n"
        var data = Data(head.utf8)
        data.append(body)
        conn.send(content: data, completion: .contentProcessed { _ in
            conn.cancel()
        })
    }

    // MARK: - Token mgmt

    private static func defaultTokenPath() -> String {
        let home = ProcessInfo.processInfo.environment["HOME"] ?? NSHomeDirectory()
        return (home as NSString).appendingPathComponent(".alma/cu/mcp-token")
    }

    private static func generateToken() -> String {
        var bytes = [UInt8](repeating: 0, count: 32)
        _ = SecRandomCopyBytes(kSecRandomDefault, bytes.count, &bytes)
        return bytes.map { String(format: "%02x", $0) }.joined()
    }

    private static func writeTokenFile(path: String, token: String) throws {
        let url = URL(fileURLWithPath: path)
        try FileManager.default.createDirectory(
            at: url.deletingLastPathComponent(), withIntermediateDirectories: true, attributes: nil
        )
        try token.data(using: .utf8)!.write(to: url, options: .atomic)
        // 0600 — readable only by the owning user; a world-readable token
        // on a shared machine would be a local privilege-escalation gift.
        chmod(path, 0o600)
    }

    // MARK: - Tool registry

    fileprivate struct Tool {
        let name: String
        let daemonCmd: String
        let description: String
        let inputSchema: [String: Any]

        func wireDescriptor() -> [String: Any] {
            return [
                "name": name,
                "description": description,
                "inputSchema": inputSchema,
            ]
        }
    }

    /// Curated v1 tool set. Not every Daemon verb is here — we expose
    /// the ones that model harnesses ask for most. More can be added
    /// incrementally without protocol changes.
    fileprivate static let tools: [Tool] = [
        Tool(
            name: "ping",
            daemonCmd: "ping",
            description: "Liveness check. Returns daemon version and uptime.",
            inputSchema: jsonObject(properties: [:], required: [])
        ),
        Tool(
            name: "list_running_apps",
            daemonCmd: "apps",
            description: "List all AX-trusted running applications on the system.",
            inputSchema: jsonObject(properties: [:], required: [])
        ),
        Tool(
            name: "list_windows",
            daemonCmd: "windows",
            description: "List the windows of a running application. Pass `pid` or `bundle`.",
            inputSchema: jsonObject(properties: [
                "pid": ["type": "integer", "description": "Process id of the target app"],
                "bundle": ["type": "string", "description": "Bundle identifier (e.g. com.apple.finder)"],
            ], required: [])
        ),
        Tool(
            name: "snapshot_window",
            daemonCmd: "get_app_state",
            description: "Return the AX tree + window geometry + screenshot path for the app's focused window. This is the canonical way to see what's on screen before acting.",
            inputSchema: jsonObject(properties: [
                "pid": ["type": "integer"],
                "bundle": ["type": "string"],
                "wakeup_seconds": ["type": "number", "description": "Seconds to wait for AX tree to populate (0.5-2.0)"],
                "include_screenshot": ["type": "boolean"],
            ], required: [])
        ),
        Tool(
            name: "click",
            daemonCmd: "click",
            description: "Click an AX element by ref (from snapshot_window) or a screen-point (x, y). Provide `ref` OR (`x`, `y`, `pid`).",
            inputSchema: jsonObject(properties: [
                "ref": ["type": "string", "description": "AX element ref e.g. 'e3' from snapshot_window"],
                "x": ["type": "number"],
                "y": ["type": "number"],
                "pid": ["type": "integer"],
                "bundle": ["type": "string"],
                "button": ["type": "string", "enum": ["left", "right", "middle"]],
                "click_count": ["type": "integer", "minimum": 1, "maximum": 3],
                "coord_space": ["type": "string", "enum": ["screen", "screenshot"], "description": "Which coord system x/y are in"],
            ], required: [])
        ),
        Tool(
            name: "type_text",
            daemonCmd: "type_text",
            description: "Type a string into the currently-focused element of an app. Uses AX setValue where possible; synthesises keystrokes otherwise.",
            inputSchema: jsonObject(properties: [
                "text": ["type": "string"],
                "pid": ["type": "integer"],
                "bundle": ["type": "string"],
                "ref": ["type": "string", "description": "Optional AX ref of the target text field"],
            ], required: ["text"])
        ),
        Tool(
            name: "press_key",
            daemonCmd: "press_key",
            description: "Press a single key combo (xdotool syntax: 'cmd+s', 'return', 'shift+tab').",
            inputSchema: jsonObject(properties: [
                "combo": ["type": "string"],
                "pid": ["type": "integer"],
                "bundle": ["type": "string"],
            ], required: ["combo"])
        ),
        Tool(
            name: "scroll",
            daemonCmd: "scroll",
            description: "Scroll an AX element by whole pages in a given direction.",
            inputSchema: jsonObject(properties: [
                "ref": ["type": "string"],
                "direction": ["type": "string", "enum": ["up", "down", "left", "right"]],
                "pages": ["type": "integer", "minimum": 1],
            ], required: ["ref", "direction"])
        ),
        Tool(
            name: "screenshot",
            daemonCmd: "shot",
            description: "Capture a single window to a JPEG file. Returns the path; caller reads the file.",
            inputSchema: jsonObject(properties: [
                "window_id": ["type": "integer"],
                "pid": ["type": "integer"],
                "bundle": ["type": "string"],
                "out": ["type": "string", "description": "Absolute output path for the JPEG"],
                "max_width": ["type": "integer"],
            ], required: ["out"])
        ),
        Tool(
            name: "open_url",
            daemonCmd: "open_url",
            description: "Open a URL via LaunchServices. Routes a URL-scheme or document URL to the handler app without simulating a click (Layer 1).",
            inputSchema: jsonObject(properties: [
                "url": ["type": "string"],
            ], required: ["url"])
        ),
        Tool(
            name: "intent",
            daemonCmd: "intent",
            description: "Invoke a pre-registered app-native intent (Layer 1 app-command dispatch). Example: intent='play_song', bundle='com.netease.163music', args={'id': 12345}.",
            inputSchema: jsonObject(properties: [
                "bundle": ["type": "string"],
                "intent": ["type": "string"],
                "args": ["type": "object"],
            ], required: ["bundle", "intent"])
        ),
        Tool(
            name: "raise_window",
            daemonCmd: "raise",
            description: "Raise (front-most) a window. Use sparingly — most computer-use flows should keep the target backgrounded.",
            inputSchema: jsonObject(properties: [
                "pid": ["type": "integer"],
                "bundle": ["type": "string"],
                "window_id": ["type": "integer"],
            ], required: [])
        ),
        Tool(
            name: "pip_open",
            daemonCmd: "pip_open",
            description: "Open a Picture-in-Picture mirror of a target window so the user can watch the agent's work without raising the app.",
            inputSchema: jsonObject(properties: [
                "window_id": ["type": "integer"],
                "pid": ["type": "integer"],
                "bundle": ["type": "string"],
                "title": ["type": "string"],
                "width": ["type": "number"],
                "height": ["type": "number"],
            ], required: [])
        ),
        Tool(
            name: "pip_close",
            daemonCmd: "pip_close",
            description: "Close one (by window_id) or all (all: true) PIP mirrors.",
            inputSchema: jsonObject(properties: [
                "window_id": ["type": "integer"],
                "all": ["type": "boolean"],
            ], required: [])
        ),
        Tool(
            name: "pip_status",
            daemonCmd: "pip_status",
            description: "List currently-open PIP sessions and armed minimise-hijacks.",
            inputSchema: jsonObject(properties: [:], required: [])
        ),
    ]

    /// Build a JSON-schema object descriptor for an MCP tool input. This
    /// is just sugar over a dict literal — MCP expects `type: object`
    /// with `properties` and `required`.
    private static func jsonObject(properties: [String: [String: Any]], required: [String]) -> [String: Any] {
        return [
            "type": "object",
            "properties": properties,
            "required": required,
        ]
    }
}

// MARK: - MCP error

fileprivate struct MCPError: Error {
    let code: Int
    let message: String
}
