// <veil-loader>: a WebGL light sweep seen through a halftone screen, as a
// vanilla custom element. Typed port of the standalone component; the shader,
// timings, mask, fallback and lifecycle are unchanged.
//
// Nothing here touches window, document or customElements at import time (the
// prerender runs in Node): defineVeilLoader() does all of that, in the browser.
//
// Attributes: colors="base,light" (hex), phase="loading|done", speed, dot
// (pitch in CSS px). CSS: --veil-radius, --veil-feather (the radius is never
// smaller than the feather). The element is decorative: aria-hidden it and put
// aria-busy on the container that is loading.

const DEFAULT_COLORS = '#161616,#e6e6e6';
const FADE_IN_S = 0.9; // light fades in after the card appears
const FADE_OUT_S = 0.5; // light fades out before the content shows
const MAX_SIDE = 2048; // backing-store cap per instance
const TIME_WRAP = 3600; // keeps shader coordinates small enough for float precision

const VERT = 'attribute vec2 aPos; void main() { gl_Position = vec4(aPos, 0.0, 1.0); }';

// Two soft bands of light sweep diagonally over a warped field. The light is
// sampled three times, slightly apart, for colored fringes, and shown
// through a rotated halftone screen whose dots are offset per channel like
// display subpixels.
const FRAG = `
    #ifdef GL_FRAGMENT_PRECISION_HIGH
    precision highp float;
    #else
    precision mediump float;
    #endif
    uniform vec2 uRes;
    uniform float uTime;
    uniform float uIntensity;
    uniform float uPitch;
    uniform vec2 uSeed;
    uniform vec3 uBase;
    uniform vec3 uLight;

    float hash(vec2 p) {
      vec3 p3 = fract(vec3(p.xyx) * 0.1031);
      p3 += dot(p3, p3.yzx + 33.33);
      return fract((p3.x + p3.y) * p3.z);
    }
    float noise(vec2 p) {
      vec2 i = floor(p);
      vec2 f = fract(p);
      vec2 u = f * f * (3.0 - 2.0 * f);
      return mix(mix(hash(i), hash(i + vec2(1.0, 0.0)), u.x),
                 mix(hash(i + vec2(0.0, 1.0)), hash(i + vec2(1.0, 1.0)), u.x), u.y);
    }
    float fbm(vec2 p) {
      float v = 0.0;
      float a = 0.5;
      mat2 m = mat2(1.6, 1.2, -1.2, 1.6);
      for (int i = 0; i < 3; i++) {
        v += a * noise(p);
        p = m * p;
        a *= 0.5;
      }
      return v;
    }

    float bands(vec2 p, float t) {
      float a1 = -0.8 + 0.35 * sin(t * 0.31);
      float a2 = -0.55 + 0.45 * sin(t * 0.23 + 2.1);
      float x1 = dot(p, vec2(cos(a1), sin(a1))) - (fract(t * 0.42) * 2.6 - 1.3);
      float x2 = dot(p, vec2(cos(a2), sin(a2))) - (fract(t * 0.42 + 0.47) * 2.6 - 1.3);
      return exp(-x1 * x1 * 9.0) + 0.75 * exp(-x2 * x2 * 16.0);
    }

    float dots(vec2 g, float level) {
      vec2 c = fract(g) - 0.5;
      float r = 0.16 + 0.18 * level;
      float aa = 1.2 / uPitch;
      return smoothstep(r + aa, r - aa, length(c));
    }

    void main() {
      vec2 fc = gl_FragCoord.xy;
      float t = uTime;
      vec2 p = (fc - 0.5 * uRes) / max(uRes.x, uRes.y);
      vec2 w = vec2(fbm(p * 2.2 + uSeed + vec2(0.0, t * 0.12)),
                    fbm(p * 2.2 + uSeed + vec2(4.3, -t * 0.1))) - 0.5;
      vec2 pw = p + w * 0.45;

      vec2 split = vec2(0.012, -0.012);
      vec3 light = vec3(bands(pw + split, t), bands(pw, t), bands(pw - split, t));
      light = clamp(light * uIntensity, 0.0, 1.0);

      float s = sin(0.45);
      float c = cos(0.45);
      vec2 g = mat2(c, -s, s, c) * fc / uPitch;
      vec3 m = vec3(dots(g + vec2(-0.22, 0.16), light.r),
                    dots(g, light.g),
                    dots(g + vec2(0.22, -0.16), light.b));
      vec3 v = light * (0.28 + 0.72 * m);

      vec3 col = mix(uBase, uLight, v);
      col += (hash(fc + fract(t * 7.0) * 97.0) - 0.5) * 0.02;
      gl_FragColor = vec4(clamp(col, 0.0, 1.0), 1.0);
    }`;

type Rgb = [number, number, number];
type UniformName = 'uRes' | 'uTime' | 'uIntensity' | 'uPitch' | 'uSeed' | 'uBase' | 'uLight';

interface ParsedColors {
	hexes: string[];
	rgb: Rgb[];
}

interface DrawParams {
	time: number;
	intensity: number;
	pitch: number;
	seed: [number, number];
	colors: Rgb[];
}

interface Renderer {
	gl: WebGLRenderingContext | null;
	canvas: HTMLCanvasElement | null;
	u: Record<UniformName, WebGLUniformLocation | null> | null;
	failed: boolean;
	ready(): boolean;
	init(): void;
	draw(target: CanvasRenderingContext2D, w: number, h: number, params: DrawParams): void;
}

// One hidden WebGL context renders every instance, and each instance copies
// its frame into its own 2D canvas. Browsers cap live WebGL contexts per page
// (Chrome drops the oldest at about 16), so a context per loader would break
// a grid of placeholders.
const renderer: Renderer = {
	gl: null,
	canvas: null,
	u: null,
	failed: false,

	ready() {
		if (this.gl) return true;
		if (this.failed) return false;
		try {
			this.init();
		} catch (err) {
			console.warn('veil-loader: WebGL unavailable, using the CSS fallback.', err);
			this.failed = true;
		}
		return Boolean(this.gl);
	},

	init() {
		const canvas = document.createElement('canvas');
		const gl = canvas.getContext('webgl', {
			alpha: false,
			antialias: false,
			depth: false,
			stencil: false,
			preserveDrawingBuffer: false,
			powerPreference: 'low-power'
		});
		if (!gl) throw new Error('no WebGL context');

		const compile = (type: number, source: string): WebGLShader => {
			const shader = gl.createShader(type)!;
			gl.shaderSource(shader, source);
			gl.compileShader(shader);
			if (!gl.getShaderParameter(shader, gl.COMPILE_STATUS)) {
				throw new Error(gl.getShaderInfoLog(shader) ?? 'shader compilation failed');
			}
			return shader;
		};
		const program = gl.createProgram();
		gl.attachShader(program, compile(gl.VERTEX_SHADER, VERT));
		gl.attachShader(program, compile(gl.FRAGMENT_SHADER, FRAG));
		gl.linkProgram(program);
		if (!gl.getProgramParameter(program, gl.LINK_STATUS)) {
			throw new Error(gl.getProgramInfoLog(program) ?? 'program link failed');
		}
		gl.useProgram(program);

		// One oversized triangle covers the viewport.
		gl.bindBuffer(gl.ARRAY_BUFFER, gl.createBuffer());
		gl.bufferData(gl.ARRAY_BUFFER, new Float32Array([-1, -1, 3, -1, -1, 3]), gl.STATIC_DRAW);
		const aPos = gl.getAttribLocation(program, 'aPos');
		gl.enableVertexAttribArray(aPos);
		gl.vertexAttribPointer(aPos, 2, gl.FLOAT, false, 0, 0);

		const u = {} as Record<UniformName, WebGLUniformLocation | null>;
		for (const name of ['uRes', 'uTime', 'uIntensity', 'uPitch', 'uSeed', 'uBase', 'uLight'] as const) {
			u[name] = gl.getUniformLocation(program, name);
		}
		canvas.addEventListener('webglcontextlost', (event) => {
			event.preventDefault();
			this.gl = null;
			this.failed = true;
		});
		this.canvas = canvas;
		this.gl = gl;
		this.u = u;
	},

	draw(target, w, h, params) {
		const { gl, canvas, u } = this;
		if (!gl || !canvas || !u) return; // draw() only runs after ready()
		if (canvas.width < w) canvas.width = w;
		if (canvas.height < h) canvas.height = h;
		gl.viewport(0, 0, w, h);
		gl.uniform2f(u.uRes, w, h);
		gl.uniform1f(u.uTime, params.time);
		gl.uniform1f(u.uIntensity, params.intensity);
		gl.uniform1f(u.uPitch, params.pitch);
		gl.uniform2f(u.uSeed, params.seed[0], params.seed[1]);
		gl.uniform3fv(u.uBase, params.colors[0]);
		gl.uniform3fv(u.uLight, params.colors[1]);
		gl.drawArrays(gl.TRIANGLES, 0, 3);
		// The viewport sits at the bottom-left of the GL canvas; 2D coordinates start at the top.
		target.drawImage(canvas, 0, canvas.height - h, w, h, 0, 0, w, h);
	}
};

// A single requestAnimationFrame loop drives every visible instance that is animating.
const FRAME = Symbol('frame');
interface Animated {
	[FRAME](dt: number): void;
}
const running = new Set<Animated>();
let rafId = 0;
let last = 0;
function tick(now: number) {
	const dt = last ? Math.min((now - last) / 1000, 0.1) : 0;
	last = now;
	for (const el of running) el[FRAME](dt);
	rafId = running.size ? requestAnimationFrame(tick) : 0;
	if (!rafId) last = 0;
}
function run(el: Animated) {
	running.add(el);
	if (!rafId) rafId = requestAnimationFrame(tick);
}
function halt(el: Animated) {
	running.delete(el);
}

function hexToRgb(hex: string): Rgb | null {
	const match = /^#?([\da-f]{3}|[\da-f]{6})$/i.exec(hex);
	if (!match) return null;
	let digits = match[1];
	if (digits.length === 3) digits = [...digits].map((d) => d + d).join('');
	const n = parseInt(digits, 16);
	return [((n >> 16) & 255) / 255, ((n >> 8) & 255) / 255, (n & 255) / 255];
}
function parseColors(value: string | null | undefined): ParsedColors {
	const hexes = String(value || '')
		.split(',')
		.map((s) => s.trim())
		.filter(Boolean);
	const rgb = hexes.map(hexToRgb);
	if (hexes.length === 2 && rgb.every(Boolean)) return { hexes, rgb: rgb as Rgb[] };
	return parseColors(DEFAULT_COLORS);
}

// The mask reproduces the original's seven layers: four feathered corner
// circles, a centre column that fades top and bottom, and two side strips
// that fade inwards. The ramp (.08 .26 .5 .74 .92 over the feather) is an
// eased step, so the edge has no visible line where the fade starts.
const MASK = `
    --r: max(var(--veil-radius, 99px), var(--veil-feather, 24px));
    --f: var(--veil-feather, 24px);
    --corner: #000 0, #000 calc(var(--r) - var(--f)),
      rgb(0 0 0 / .92) calc(var(--r) - var(--f) * .84),
      rgb(0 0 0 / .74) calc(var(--r) - var(--f) * .67),
      rgb(0 0 0 / .5) calc(var(--r) - var(--f) * .5),
      rgb(0 0 0 / .26) calc(var(--r) - var(--f) * .33),
      rgb(0 0 0 / .08) calc(var(--r) - var(--f) * .16),
      transparent var(--r);
    --fade-in: transparent,
      rgb(0 0 0 / .08) calc(var(--f) * .16),
      rgb(0 0 0 / .26) calc(var(--f) * .33),
      rgb(0 0 0 / .5) calc(var(--f) * .5),
      rgb(0 0 0 / .74) calc(var(--f) * .67),
      rgb(0 0 0 / .92) calc(var(--f) * .84),
      #000 var(--f);
    --fade-out: #000 calc(100% - var(--f)),
      rgb(0 0 0 / .92) calc(100% - var(--f) * .84),
      rgb(0 0 0 / .74) calc(100% - var(--f) * .67),
      rgb(0 0 0 / .5) calc(100% - var(--f) * .5),
      rgb(0 0 0 / .26) calc(100% - var(--f) * .33),
      rgb(0 0 0 / .08) calc(100% - var(--f) * .16),
      transparent;
    border-radius: var(--r);
    mask-image:
      radial-gradient(var(--r) at var(--r) var(--r), var(--corner)),
      radial-gradient(var(--r) at 0 var(--r), var(--corner)),
      radial-gradient(var(--r) at var(--r) 0, var(--corner)),
      radial-gradient(var(--r) at 0 0, var(--corner)),
      linear-gradient(var(--fade-in), var(--fade-out)),
      linear-gradient(to right, var(--fade-in), #000 100%),
      linear-gradient(to left, var(--fade-in), #000 100%);
    mask-position: 0 0, 100% 0, 0 100%, 100% 100%, var(--r) 0, 0 var(--r), 100% var(--r);
    mask-size:
      var(--r) var(--r), var(--r) var(--r), var(--r) var(--r), var(--r) var(--r),
      calc(100% - 2 * var(--r)) 100%,
      var(--r) calc(100% - 2 * var(--r)),
      var(--r) calc(100% - 2 * var(--r));
    mask-repeat: no-repeat;
    mask-composite: add;`;

const STYLES = `
    :host { display: block; position: relative; aspect-ratio: 1; }
    :host([hidden]) { display: none; }
    [hidden] { display: none !important; }

    .content {
      position: absolute;
      inset: 0;
      display: grid;
      opacity: 0;
      filter: blur(16px);
      visibility: hidden;
      transition: opacity .3s ease, filter .3s ease, visibility 0s .3s;
    }
    ::slotted(*) { width: 100%; height: 100%; min-width: 0; min-height: 0; }

    .veil {
      position: absolute;
      inset: 0;
      width: 100%;
      height: 100%;
      ${MASK}
      transition: opacity .3s ease;
    }

    /* Done: the light fades out first (in the shader), then the bare card
       gives way to the content, which arrives blurred and sharpens. */
    :host([phase="done"]) .veil { opacity: 0; transition: opacity .45s ease ${FADE_OUT_S}s; }
    :host([phase="done"]) .content {
      opacity: 1;
      filter: blur(0);
      visibility: visible;
      transition: opacity .5s ease ${FADE_OUT_S + 0.1}s, filter .9s ease ${FADE_OUT_S + 0.1}s, visibility 0s;
    }

    /* Fallback when WebGL is unavailable: a diagonal band of light. */
    .fallback {
      background:
        linear-gradient(135deg, transparent 35%, color-mix(in srgb, var(--light) 45%, transparent) 50%, transparent 65%) 0 0 / 300% 300%,
        var(--base);
      animation: sweep 2.4s linear infinite;
    }
    @keyframes sweep {
      from { background-position: 100% 100%, 0 0; }
      to { background-position: 0% 0%, 0 0; }
    }

    @media (prefers-reduced-motion: reduce) {
      .fallback { animation-duration: 9.6s; }
      :host([phase="done"]) .content { filter: none; }
    }`;

/** Registers <veil-loader> once; a no-op outside the browser or when already registered. */
export function defineVeilLoader(): void {
	if (typeof customElements === 'undefined' || customElements.get('veil-loader')) return;

	const reducedMotion = matchMedia('(prefers-reduced-motion: reduce)');

	class VeilLoader extends HTMLElement implements Animated {
		static observedAttributes = ['colors', 'phase'];

		#canvas: HTMLCanvasElement;
		#fallback: HTMLElement;
		#ctx: CanvasRenderingContext2D | null = null;
		#resizeObserver: ResizeObserver | null = null;
		#visibilityObserver: IntersectionObserver | null = null;
		#visible = false;
		#time = 0;
		#intensity = 0;
		#seed: [number, number] = [Math.random() * 10, Math.random() * 10];
		#colors = parseColors(DEFAULT_COLORS);
		#w = 0;
		#h = 0;
		#pxRatio = 1;

		constructor() {
			super();
			const root = this.attachShadow({ mode: 'open' });
			root.innerHTML = `<style>${STYLES}</style>
        <div class="content" part="content"><slot></slot></div>
        <canvas class="veil" part="veil" aria-hidden="true"></canvas>
        <div class="veil fallback" part="veil" aria-hidden="true" hidden></div>`;
			this.#canvas = root.querySelector('canvas')!;
			this.#fallback = root.querySelector<HTMLElement>('.fallback')!;
		}

		get phase(): 'loading' | 'done' {
			return this.getAttribute('phase') === 'done' ? 'done' : 'loading';
		}
		set phase(value: string) {
			this.setAttribute('phase', value === 'done' ? 'done' : 'loading');
		}

		get speed(): number {
			const v = parseFloat(this.getAttribute('speed') ?? '');
			return Number.isFinite(v) && v >= 0 ? v : 1;
		}
		get dot(): number {
			const v = parseFloat(this.getAttribute('dot') ?? '');
			return Number.isFinite(v) ? Math.min(Math.max(v, 2), 40) : 7;
		}

		/** 'webgl', 'css' (fallback) or 'pending' before the first frame. */
		get renderer(): 'webgl' | 'css' | 'pending' {
			if (renderer.failed) return 'css';
			return renderer.gl ? 'webgl' : 'pending';
		}

		connectedCallback() {
			this.#ctx ??= this.#canvas.getContext('2d', { alpha: false });
			this.#applyColors();
			this.#resizeObserver = new ResizeObserver(([entry]) => this.#resize(entry.contentRect));
			this.#resizeObserver.observe(this);
			this.#visibilityObserver = new IntersectionObserver(([entry]) => {
				this.#visible = entry.isIntersecting;
				this.#sync();
			});
			this.#visibilityObserver.observe(this);
		}

		disconnectedCallback() {
			this.#resizeObserver?.disconnect();
			this.#visibilityObserver?.disconnect();
			this.#resizeObserver = null;
			this.#visibilityObserver = null;
			this.#visible = false;
			halt(this);
		}

		attributeChangedCallback(name: string, oldValue: string | null, newValue: string | null) {
			if (oldValue === newValue) return;
			if (name === 'colors') {
				this.#applyColors();
				if (!running.has(this)) this.#draw();
			}
			if (name === 'phase') this.#sync();
		}

		[FRAME](dt: number) {
			const slow = reducedMotion.matches ? 0.25 : 1;
			this.#time = (this.#time + dt * this.speed * slow) % TIME_WRAP;
			if (this.phase === 'loading') this.#intensity = Math.min(1, this.#intensity + dt / FADE_IN_S);
			else this.#intensity = Math.max(0, this.#intensity - dt / FADE_OUT_S);
			this.#draw();
			if (this.phase === 'done' && this.#intensity === 0) halt(this);
		}

		#sync() {
			const active = this.phase === 'loading' || this.#intensity > 0;
			if (this.isConnected && this.#visible && active) run(this);
			else halt(this);
		}

		#resize({ width, height }: DOMRectReadOnly) {
			// Device resolution, so the halftone dots stay crisp on high-DPI screens.
			const dpr = Math.min(window.devicePixelRatio || 1, 2);
			this.#w = Math.max(1, Math.min(MAX_SIDE, Math.round(width * dpr)));
			this.#h = Math.max(1, Math.min(MAX_SIDE, Math.round(height * dpr)));
			this.#pxRatio = width > 0 ? this.#w / width : dpr;
			this.#canvas.width = this.#w;
			this.#canvas.height = this.#h;
			this.#draw(); // resizing clears the canvas, so repaint even while paused
		}

		#applyColors() {
			this.#colors = parseColors(this.getAttribute('colors'));
			this.#fallback.style.setProperty('--base', this.#colors.hexes[0]);
			this.#fallback.style.setProperty('--light', this.#colors.hexes[1]);
		}

		#draw() {
			if (!this.#ctx || !this.#w) return;
			const webgl = renderer.ready();
			this.#canvas.hidden = !webgl;
			this.#fallback.hidden = webgl;
			if (!webgl) {
				halt(this); // the CSS animation drives the fallback
				return;
			}
			const i = this.#intensity;
			renderer.draw(this.#ctx, this.#w, this.#h, {
				time: this.#time,
				intensity: i * i * (3 - 2 * i),
				pitch: this.dot * this.#pxRatio,
				seed: this.#seed,
				colors: this.#colors.rgb
			});
		}
	}

	customElements.define('veil-loader', VeilLoader);
}
