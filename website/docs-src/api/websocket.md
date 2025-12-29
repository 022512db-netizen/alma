# WebSocket API

Real-time communication via WebSocket connections.

## Overview

Alma uses WebSocket for:
- Streaming chat responses
- Thread synchronization
- Settings updates
- Provider changes

## Connection

Connect to the WebSocket server:

```javascript
const ws = new WebSocket('ws://localhost:23001/ws/threads');

ws.onopen = () => {
  console.log('Connected');
};

ws.onmessage = (event) => {
  const data = JSON.parse(event.data);
  console.log('Received:', data);
};

ws.onclose = () => {
  console.log('Disconnected');
};
```

## Endpoints

### /ws/threads

Thread and message synchronization.

**Events Received:**

```typescript
// Thread created
{
  "type": "thread:created",
  "thread": {
    "id": "thread-uuid",
    "title": "New Chat",
    "createdAt": "2024-01-15T10:30:00Z"
  }
}

// Thread updated
{
  "type": "thread:updated",
  "thread": {
    "id": "thread-uuid",
    "title": "Updated Title"
  }
}

// Thread deleted
{
  "type": "thread:deleted",
  "threadId": "thread-uuid"
}

// Message added
{
  "type": "message:created",
  "threadId": "thread-uuid",
  "message": {
    "id": "msg-uuid",
    "role": "assistant",
    "content": "Hello!"
  }
}

// Streaming chunk
{
  "type": "stream:chunk",
  "threadId": "thread-uuid",
  "messageId": "msg-uuid",
  "content": "Hello"
}

// Stream complete
{
  "type": "stream:complete",
  "threadId": "thread-uuid",
  "messageId": "msg-uuid"
}

// Stream error
{
  "type": "stream:error",
  "threadId": "thread-uuid",
  "error": "Error message"
}
```

**Events Sent:**

```typescript
// Subscribe to thread
{
  "type": "subscribe",
  "threadId": "thread-uuid"
}

// Unsubscribe from thread
{
  "type": "unsubscribe",
  "threadId": "thread-uuid"
}

// Cancel generation
{
  "type": "cancel",
  "threadId": "thread-uuid"
}
```

### /ws/settings

Settings synchronization across windows.

**Events Received:**

```typescript
// Settings updated
{
  "type": "settings:updated",
  "settings": {
    "theme": "dark",
    "temperature": 0.7
  }
}

// Specific setting changed
{
  "type": "settings:changed",
  "key": "theme",
  "value": "light"
}
```

### /ws/providers

Provider configuration changes.

**Events Received:**

```typescript
// Provider added
{
  "type": "provider:created",
  "provider": {
    "id": "provider-uuid",
    "name": "New Provider",
    "type": "openai-compatible"
  }
}

// Provider updated
{
  "type": "provider:updated",
  "provider": {
    "id": "provider-uuid",
    "name": "Updated Name"
  }
}

// Provider deleted
{
  "type": "provider:deleted",
  "providerId": "provider-uuid"
}

// Models refreshed
{
  "type": "provider:models",
  "providerId": "provider-uuid",
  "models": ["gpt-4o", "gpt-4o-mini"]
}
```

## Streaming Chat

To stream chat responses via WebSocket:

1. Connect to `/ws/threads`
2. Subscribe to the thread
3. Send chat request via REST API with `stream: true`
4. Receive streaming chunks via WebSocket

```javascript
// 1. Connect
const ws = new WebSocket('ws://localhost:23001/ws/threads');

ws.onopen = () => {
  // 2. Subscribe
  ws.send(JSON.stringify({
    type: 'subscribe',
    threadId: 'thread-uuid'
  }));
};

// 3. Handle streaming
ws.onmessage = (event) => {
  const data = JSON.parse(event.data);

  switch (data.type) {
    case 'stream:chunk':
      process.stdout.write(data.content);
      break;
    case 'stream:complete':
      console.log('\nDone!');
      break;
    case 'stream:error':
      console.error('Error:', data.error);
      break;
  }
};

// 4. Send chat request
await fetch('http://localhost:23001/api/chat/completions', {
  method: 'POST',
  headers: { 'Content-Type': 'application/json' },
  body: JSON.stringify({
    model: 'OpenAI:gpt-4o',
    messages: [{ role: 'user', content: 'Hello!' }],
    stream: true,
    threadId: 'thread-uuid'
  })
});
```

## Reconnection

Implement automatic reconnection for reliability:

```javascript
class AlmaWebSocket {
  constructor(endpoint) {
    this.endpoint = endpoint;
    this.reconnectDelay = 1000;
    this.maxDelay = 30000;
    this.connect();
  }

  connect() {
    this.ws = new WebSocket(`ws://localhost:23001${this.endpoint}`);

    this.ws.onopen = () => {
      console.log('Connected');
      this.reconnectDelay = 1000;
    };

    this.ws.onclose = () => {
      console.log('Disconnected, reconnecting...');
      setTimeout(() => this.connect(), this.reconnectDelay);
      this.reconnectDelay = Math.min(
        this.reconnectDelay * 2,
        this.maxDelay
      );
    };

    this.ws.onerror = (error) => {
      console.error('WebSocket error:', error);
    };
  }

  send(data) {
    if (this.ws.readyState === WebSocket.OPEN) {
      this.ws.send(JSON.stringify(data));
    }
  }
}
```

## Message Format

All WebSocket messages use JSON format:

```typescript
interface WebSocketMessage {
  type: string;          // Event type
  [key: string]: any;    // Event-specific data
}
```

## Heartbeat

The server sends periodic ping messages. Respond with pong to keep the connection alive:

```javascript
ws.onmessage = (event) => {
  const data = JSON.parse(event.data);

  if (data.type === 'ping') {
    ws.send(JSON.stringify({ type: 'pong' }));
    return;
  }

  // Handle other messages
};
```

## Error Handling

WebSocket errors include:

```typescript
{
  "type": "error",
  "code": "INVALID_MESSAGE",
  "message": "Invalid JSON format"
}
```

Common error codes:
| Code | Description |
|------|-------------|
| INVALID_MESSAGE | Malformed message |
| UNAUTHORIZED | Authentication required |
| NOT_FOUND | Resource not found |
| RATE_LIMITED | Too many requests |
