/**
 * Liquid-glass orb — a WebGPU loading indicator.
 *
 * NOT WIRED TO ANY LOADING STATE RIGHT NOW — kept deliberately (see
 * components/ui/liquid-orb.tsx). Reverted for visual fit, not for faults.
 *
 * The shader is vendored from the MIT-licensed Liquid Orb Editor
 * (https://github.com/lersent001/orb); see liquidOrb.effect.wgsl for the
 * notice. The entry points below mirror upstream's own src/shader-source.ts,
 * which keeps the vendored effect file a clean diff against theirs.
 *
 * What differs from upstream's renderer, and why: theirs drives ONE canvas on
 * an editor page, so it creates a device, pipeline and rAF loop per canvas.
 * Alma's orbs are small inline indicators and several can be alive at once
 * (one per activity gap), so this module keeps a SINGLE GPUDevice, shader
 * module and pipeline for the whole app, gives each instance only its own
 * canvas context + uniform buffer + bind group, and drives every live instance
 * from ONE rAF loop. Instances that scroll out of view, or a window that goes
 * hidden, stop being drawn without tearing anything down.
 */
import effectSource from './liquidOrb.effect.wgsl?raw';

// Entry points, kept byte-identical in behaviour to upstream's shader-source.ts:
// premultiplied output, fully transparent outside the ball, so the orb sits on
// any Alma background without a plate behind it.
const ENTRY_POINTS = `
struct VOut {
  @builtin(position) pos: vec4<f32>,
  @location(0) uv: vec2<f32>,
};

@vertex
fn vs_main(@builtin(vertex_index) i: u32) -> VOut {
  var p = array<vec2<f32>, 3>(
    vec2<f32>(-1.0, -1.0),
    vec2<f32>( 3.0, -1.0),
    vec2<f32>(-1.0,  3.0),
  );
  var out: VOut;
  out.pos = vec4<f32>(p[i], 0.0, 1.0);
  let uv01 = (p[i] + vec2<f32>(1.0)) * 0.5;
  out.uv = vec2<f32>(uv01.x, 1.0 - uv01.y);
  return out;
}

@fragment
fn fs_main(in: VOut) -> @location(0) vec4<f32> {
  let c = orbGlassLiquidAnim(in.uv);

  let fc = vec2<f32>(in.uv.x, 1.0 - in.uv.y) * u.size;
  let uv = (2.0 * fc - u.size) / max(min(u.size.x, u.size.y), 1.0);
  let rad = max(u.radius, 0.05);
  let t = u.time * u.speed;
  let contourRad = rad * glsContourScale(uv, t, u.contourDeform);
  let pd = length(uv) / contourRad;
  let ballA = 1.0 - smoothstep(
    0.99 - mfEdgeD(u.edgeSoftness),
    1.01 + mfEdgeD(u.edgeSoftness),
    pd,
  );
  let lum = max(c.r, max(c.g, c.b));
  let q = (2.0 * fc - u.size) / u.size;
  let fitEnd = 1.0;
  let fitFeather = 2.0 / max(min(u.size.x, u.size.y), 1.0);
  let fitStart = min(mix(contourRad, fitEnd, 0.5), fitEnd - fitFeather);
  let fit = 1.0 - smoothstep(fitStart, fitEnd, max(abs(q.x), abs(q.y)));
  let alpha = select(ballA, max(ballA, lum), u.edgeGlow > 0.0);

  return vec4<f32>(c.rgb * fit, clamp(alpha, 0.0, 1.0) * fit);
}
`;

const SHADER_SOURCE = `${effectSource}\n${ENTRY_POINTS}`;

/** Uniform slot count — upstream packs into a fixed 128-float buffer. */
const UNIFORM_FLOATS = 128;

export interface LiquidOrbParams {
    speed: number;
    radius: number;
    zoom: number;
    warp: number;
    ridgeAmt: number;
    sharp: number;
    shade: number;
    sheen: number;
    gloss: number;
    shellMidAlpha: number;
    shellEdgeAlpha: number;
    exposure: number;
    /** Upstream's flow-field index (chrome = 12, chromaticMetal = 22). */
    styleFlowIndex: number;
    edgeSoftness: number;
    edgeGlow: number;
    glassEnabled: boolean;
    glassOpacity: number;
    contourDeform: number;
    bandDensity: number;
    chromaticShift: number;
    metalScale: number;
    metalStretch: number;
    metalAngle: number;
    metalOffset: number;
    metalPhase: number;
    metalEvolution: number;
    metalRoughness: number;
    metalDepth: number;
    colorA: string;
    colorB: string;
    colorC: string;
    colorD: string;
    highlightColor: string;
    shellInner: string;
    shellMid: string;
    shellEdge: string;
    sheenColor: string;
    specColor: string;
    canvasColor: string;
    glowColor: string;
}

/**
 * The look picked in the editor: chromatic metal / glass — a near-white body
 * with an iridescent shell (cyan mid, coral edge) and a cool glow.
 */
export const LIQUID_ORB_PARAMS: LiquidOrbParams = {
    speed: 1.12,
    // Framing, not material: the editor's 0.72 leaves a wide margin, which at
    // a 20px inline size shrinks the ball to an illegible dot. 0.95 fills the
    // canvas so the material reads at indicator scale; every other value below
    // is exactly as picked in the editor.
    radius: 0.95,
    zoom: 0.3,
    warp: 3,
    ridgeAmt: 0.5,
    sharp: 2.2,
    shade: 0.1,
    sheen: 0.14,
    gloss: 0.46,
    shellMidAlpha: 0.2,
    shellEdgeAlpha: 0.16,
    exposure: 1.08,
    styleFlowIndex: 22, // chromaticMetal
    edgeSoftness: 0.005,
    edgeGlow: 0,
    glassEnabled: true,
    glassOpacity: 0.54,
    contourDeform: 0,
    bandDensity: 2,
    chromaticShift: 0.42,
    metalScale: 0.77,
    metalStretch: 0.23,
    metalAngle: 65,
    metalOffset: 0,
    metalPhase: 0,
    metalEvolution: 1,
    metalRoughness: 0.16,
    metalDepth: 0.38,
    colorA: '#FBFCFB',
    colorB: '#7F8683',
    colorC: '#D6DAD8',
    colorD: '#33373A',
    highlightColor: '#FFFFFF',
    shellInner: '#F7FCFF',
    shellMid: '#6EDCFF',
    shellEdge: '#FF806D',
    sheenColor: '#F7FCFF',
    specColor: '#D9F3FF',
    canvasColor: '#050606',
    glowColor: '#BDEFFF',
};

// Upstream's palette stops. Unused by this style, but the buffer layout
// is fixed, so they are written to keep every slot at its documented offset.
const PALETTE_STOPS = ['#F7FBFF', '#EFF6FD', '#E0EEF9', '#D4E6F7', '#BBD5F3', '#A6C7F0', '#87B0EB', '#6F9EE8', '#6F9EE8', '#6F9EE8', '#6F9EE8', '#6F9EE8'];

function rgba(hex: string): [number, number, number, number] {
    const v = hex.replace('#', '');
    return [parseInt(v.slice(0, 2), 16) / 255, parseInt(v.slice(2, 4), 16) / 255, parseInt(v.slice(4, 6), 16) / 255, 1];
}

function writeUniforms(target: Float32Array, width: number, height: number, time: number, p: LiquidOrbParams): void {
    target.fill(0);
    target[0] = width;
    target[1] = height;
    target[2] = time;
    target.set(
        [
            p.speed,
            p.radius,
            p.zoom,
            p.warp,
            p.ridgeAmt,
            p.sharp,
            p.shade,
            p.sheen,
            p.gloss,
            p.shellMidAlpha,
            p.shellEdgeAlpha,
            p.exposure,
            p.styleFlowIndex,
            p.edgeSoftness,
            p.edgeGlow,
            0,
            p.glassEnabled ? 1 : 0,
            p.glassOpacity,
            p.contourDeform,
            p.bandDensity,
            p.chromaticShift,
            p.metalScale,
            p.metalStretch,
            p.metalAngle,
            p.metalOffset,
            p.metalPhase,
            p.metalEvolution,
            p.metalRoughness,
            p.metalDepth,
        ],
        3
    );
    const colors = [
        p.colorA,
        p.colorB,
        p.colorC,
        p.colorD,
        p.highlightColor,
        p.shellInner,
        p.shellMid,
        p.shellEdge,
        p.sheenColor,
        p.specColor,
        p.canvasColor,
        p.glowColor,
        ...PALETTE_STOPS,
    ];
    colors.forEach((hex, i) => target.set(rgba(hex), 32 + i * 4));
}

// ---------------------------------------------------------------------------
// Shared GPU objects — created once, on first use, for the whole app.
// ---------------------------------------------------------------------------

interface SharedGpu {
    device: GPUDevice;
    pipeline: GPURenderPipeline;
    format: GPUTextureFormat;
}

let sharedPromise: Promise<SharedGpu | null> | null = null;

/** null = this machine can't run it; callers must fall back, never blank out. */
export function getSharedGpu(): Promise<SharedGpu | null> {
    if (!sharedPromise) {
        sharedPromise = (async () => {
            try {
                if (typeof navigator === 'undefined' || !navigator.gpu) return null;
                const adapter = await navigator.gpu.requestAdapter();
                if (!adapter) return null;
                const device = await adapter.requestDevice();
                const format = navigator.gpu.getPreferredCanvasFormat();
                const module = device.createShaderModule({ label: 'alma-liquid-orb', code: SHADER_SOURCE });
                const info = await module.getCompilationInfo();
                const errors = info.messages.filter(m => m.type === 'error');
                if (errors.length) {
                    console.warn('[LiquidOrb] shader compilation failed:', errors.map(m => `${m.lineNum}:${m.linePos} ${m.message}`).join('\n'));
                    device.destroy();
                    return null;
                }
                const pipeline = device.createRenderPipeline({
                    label: 'alma-liquid-orb-pipeline',
                    layout: 'auto',
                    vertex: { module, entryPoint: 'vs_main' },
                    fragment: { module, entryPoint: 'fs_main', targets: [{ format }] },
                    primitive: { topology: 'triangle-list' },
                });
                // A lost device invalidates every instance; drop the cache so a
                // later mount re-negotiates instead of drawing into a corpse.
                void device.lost.then(() => {
                    sharedPromise = null;
                    for (const inst of instances) inst.dead = true;
                });
                return { device, pipeline, format };
            } catch (err) {
                console.warn('[LiquidOrb] WebGPU unavailable:', err instanceof Error ? err.message : err);
                return null;
            }
        })();
    }
    return sharedPromise;
}

interface Instance {
    canvas: HTMLCanvasElement;
    context: GPUCanvasContext;
    uniforms: Float32Array;
    buffer: GPUBuffer;
    bindGroup: GPUBindGroup;
    params: LiquidOrbParams;
    startedAt: number;
    visible: boolean;
    dead: boolean;
}

const instances = new Set<Instance>();
let rafId = 0;

function tick(now: number): void {
    rafId = 0;
    const gpu = sharedGpuSync;
    if (!gpu || instances.size === 0) return;
    const drawable = [...instances].filter(i => i.visible && !i.dead && i.canvas.isConnected);
    if (drawable.length) {
        // One encoder for the whole frame, but each instance is isolated: a
        // single bad canvas (a context that failed to reconfigure, a texture
        // that can't be acquired) must not take every other orb down with it.
        // Without this, one throw here silently freezes every indicator in the
        // app — the loop stops rescheduling and nothing ever paints again.
        const encoder = gpu.device.createCommandEncoder();
        let encoded = 0;
        for (const inst of drawable) {
            try {
                const dpr = Math.min(window.devicePixelRatio || 1, 2);
                const w = Math.max(1, Math.floor(inst.canvas.clientWidth * dpr));
                const h = Math.max(1, Math.floor(inst.canvas.clientHeight * dpr));
                if (inst.canvas.width !== w || inst.canvas.height !== h) {
                    inst.canvas.width = w;
                    inst.canvas.height = h;
                    // Resizing drops the swap chain, so the context has to be
                    // configured again before the next getCurrentTexture().
                    inst.context.configure({ device: gpu.device, format: gpu.format, alphaMode: 'premultiplied' });
                }
                writeUniforms(inst.uniforms, inst.canvas.width, inst.canvas.height, (now - inst.startedAt) / 1000, inst.params);
                gpu.device.queue.writeBuffer(inst.buffer, 0, inst.uniforms.buffer, inst.uniforms.byteOffset, inst.uniforms.byteLength);
                const pass = encoder.beginRenderPass({
                    colorAttachments: [
                        {
                            view: inst.context.getCurrentTexture().createView(),
                            clearValue: { r: 0, g: 0, b: 0, a: 0 },
                            loadOp: 'clear',
                            storeOp: 'store',
                        },
                    ],
                });
                pass.setPipeline(gpu.pipeline);
                pass.setBindGroup(0, inst.bindGroup);
                pass.draw(3, 1, 0, 0);
                pass.end();
                encoded += 1;
            } catch (err) {
                inst.dead = true; // its React host falls back on the next mount
                console.warn('[LiquidOrb] instance dropped:', err instanceof Error ? err.message : err);
            }
        }
        try {
            if (encoded) gpu.device.queue.submit([encoder.finish()]);
        } catch (err) {
            console.warn('[LiquidOrb] frame submit failed:', err instanceof Error ? err.message : err);
        }
    }
    schedule();
}

let sharedGpuSync: SharedGpu | null = null;

function schedule(): void {
    if (rafId || instances.size === 0 || typeof requestAnimationFrame === 'undefined') return;
    if (typeof document !== 'undefined' && document.hidden) return; // resumed by the visibility listener
    rafId = requestAnimationFrame(tick);
}

if (typeof document !== 'undefined') {
    document.addEventListener('visibilitychange', () => {
        if (!document.hidden) schedule();
    });
}

export interface AttachResult {
    setVisible(visible: boolean): void;
    dispose(): void;
}

/**
 * Attach one canvas to the shared renderer. Resolves to null when WebGPU is
 * unavailable — the caller is expected to render its fallback orb instead.
 */
export async function attachLiquidOrb(canvas: HTMLCanvasElement, params: LiquidOrbParams): Promise<AttachResult | null> {
    const gpu = await getSharedGpu();
    if (!gpu) return null;
    sharedGpuSync = gpu;
    const context = canvas.getContext('webgpu');
    if (!context) return null;
    context.configure({ device: gpu.device, format: gpu.format, alphaMode: 'premultiplied' });
    const uniforms = new Float32Array(UNIFORM_FLOATS);
    const buffer = gpu.device.createBuffer({ size: uniforms.byteLength, usage: GPUBufferUsage.UNIFORM | GPUBufferUsage.COPY_DST });
    const bindGroup = gpu.device.createBindGroup({
        layout: gpu.pipeline.getBindGroupLayout(0),
        entries: [{ binding: 0, resource: { buffer } }],
    });
    const inst: Instance = {
        canvas,
        context,
        uniforms,
        buffer,
        bindGroup,
        params,
        // Stagger phase per instance so several orbs on screen don't pulse in
        // lockstep, which reads as one animation duplicated rather than
        // several things being alive.
        startedAt: performance.now() - Math.random() * 4000,
        visible: true,
        dead: false,
    };
    instances.add(inst);
    schedule();
    return {
        setVisible(visible: boolean) {
            inst.visible = visible;
            if (visible) schedule();
        },
        dispose() {
            instances.delete(inst);
            buffer.destroy();
            if (instances.size === 0 && rafId) {
                cancelAnimationFrame(rafId);
                rafId = 0;
            }
        },
    };
}
