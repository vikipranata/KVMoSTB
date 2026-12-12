/*
Console correctness fixture for cmd/kvmostb/web/app.js (audit u7).
Runs app.js in a node:vm context with a stub DOM/fetch/WebSocket, then:
  A. typeText() clipboard->HID encoding, round-tripped through a guest
     keyboard simulator (caps/shift semantics), caps off and caps on.
  B. isoMounted() state: driven by the /api/status iso_file value, not by
     DOM readback, so the placeholder can never fake a mount.
  C. URL sinks: streamURL(), cid query, resolution query construction.
Usage: node check_test.cjs [path-to-app.js]
*/
"use strict";
const fs = require("fs");
const vm = require("vm");

const APP = process.argv[2] ||
	require("path").join(__dirname, "app.js");
const SRC = fs.readFileSync(APP, "utf8");

/* ---- guest keyboard simulator: HID frames -> typed text ---- */
const SHIFTED_DIGITS = { 48: ")", 49: "!", 50: "@", 51: "#", 52: "$", 53: "%", 54: "^", 55: "&", 56: "*", 57: "(" };
function simulate(frames) {
	let caps = false, shift = false, out = "";
	for (const f of frames) {
		if (f.keycode === 16) { shift = f.event === 0; continue; }
		if (f.keycode === 20) { if (f.event === 0) caps = !caps; continue; }
		if (f.event !== 0) continue; // releases of other codes change nothing
		const k = f.keycode;
		if (k >= 65 && k <= 90) out += (shift !== caps) ? String.fromCharCode(k) : String.fromCharCode(k + 32);
		else if (k >= 48 && k <= 57) out += shift ? SHIFTED_DIGITS[k] : String(k - 48);
		else if (k === 32) out += " ";
		else if (k === 9) out += "\t";
		else if (k === 13) out += "\n";
		else if (k === 192) out += shift ? "~" : "`";
		else if (k === 189) out += shift ? "_" : "-";
		else if (k === 187) out += shift ? "+" : "=";
		else if (k === 220) out += shift ? "|" : "\\";
		else if (k === 219) out += shift ? "{" : "[";
		else if (k === 221) out += shift ? "}" : "]";
		else if (k === 186) out += shift ? ":" : ";";
		else if (k === 191) out += shift ? "?" : "/";
		else if (k === 188) out += shift ? "<" : ",";
		else if (k === 190) out += shift ? ">" : ".";
		else if (k === 222) out += shift ? '"' : "'";
		else out += "\uFFFD";
	}
	return out;
}

/* ---- stub DOM / environment ---- */
function makeEl(tag) {
	return {
		tagName: (tag || "div").toUpperCase(),
		id: "", textContent: "", value: "", hidden: false, disabled: false, title: "",
		innerHTML: "", src: "", download: "", href: "", className: "", type: "",
		naturalWidth: 0, naturalHeight: 0,
		style: { display: "", setProperty() {} },
		dataset: {}, attrs: {}, _listeners: {}, _children: [],
		classList: {
			_s: new Set(),
			toggle(c, f) {
				const want = f === undefined ? !this._s.has(c) : !!f;
				want ? this._s.add(c) : this._s.delete(c);
				return want;
			},
			contains(c) { return this._s.has(c); },
			add(c) { this._s.add(c); },
			remove(c) { this._s.delete(c); },
		},
		setAttribute(k, v) { this.attrs[k] = String(v); },
		getAttribute(k) { return k in this.attrs ? this.attrs[k] : null; },
		removeAttribute(k) { delete this.attrs[k]; },
		appendChild(c) { this._children.push(c); return c; },
		addEventListener(t, fn) { this._listeners[t] = fn; },
		click() { if (this._listeners.click) this._listeners.click({}); },
		setPointerCapture() {},
		getBoundingClientRect() { return { left: 0, top: 0, width: 100, height: 100 }; },
		requestFullscreen() { return Promise.resolve(); },
		focus() {},
	};
}

function build(src, statusOverrides) {
	const els = new Map();
	const el = (id) => {
		if (!els.has(id)) { const e = makeEl("div"); e.id = id; els.set(id, e); }
		return els.get(id);
	};
	const frames = [];   // HID frames sent over the stub WebSocket
	const fetches = [];  // {url, method}
	const alerts = [];
	const winListeners = {};
	const docListeners = {};

	const DEFAULT_STATUS = Object.assign({
		video_device: "stub", capturing: false, width: 0, height: 0, fps: 0,
		bitrate_bps: 0, udc_state: "", version: "test", iso_file: "",
		power_on_source: "", power_on_mac: "", power_on_error: "",
		stream_cid: "", stream_sessions: [], stream_handoff: null,
	}, statusOverrides || {});

	const fetchStub = (url, opts = {}) => {
		fetches.push({ url, method: opts.method || "GET" });
		let body = {};
		if (url.startsWith("/api/status")) body = DEFAULT_STATUS;
		else if (url.startsWith("/api/video/resolutions")) body = [];
		else if (url.startsWith("/api/iso/list")) body = [];
		else if (url.startsWith("/api/iso/mount")) body = { ok: true };
		return Promise.resolve({ status: 200, ok: true, statusText: "OK", json: async () => body });
	};

	const wsInstances = [];
	class WS {
		constructor(url) { this.url = url; this.readyState = 1; wsInstances.push(this); }
		send(d) { frames.push(JSON.parse(d)); }
		close() { this.readyState = 3; }
	}
	WS.OPEN = 1;

	const documentStub = {
		getElementById: el,
		createElement: (tag) => makeEl(tag),
		querySelectorAll: () => [],
		addEventListener: (t, fn) => { docListeners[t] = fn; },
		documentElement: el("html"),
		fullscreenElement: null,
		exitFullscreen: () => {},
	};

	const sandbox = {
		document: documentStub,
		window: { addEventListener: (t, fn) => { winListeners[t] = fn; }, fullscreenElement: null },
		addEventListener: (t, fn) => { winListeners[t] = fn; },
		location: { pathname: "/", protocol: "http:", host: "box.local:8443", href: "" },
		localStorage: (() => { const m = new Map(); return {
			getItem: (k) => (m.has(k) ? m.get(k) : null),
			setItem: (k, v) => m.set(k, String(v)),
		}; })(),
		fetch: fetchStub,
		WebSocket: WS,
		KeyboardEvent: { DOM_KEY_LOCATION_RIGHT: 2, DOM_KEY_LOCATION_NUMPAD: 3 },
		navigator: { sendBeacon: () => true },
		setInterval: () => 0,
		setTimeout: (fn) => { fn(); return 0; },
		clearTimeout: () => {},
		alert: (m) => alerts.push(String(m)),
		URL: { createObjectURL: () => "blob:stub", revokeObjectURL: () => {} },
		console,
	};
	vm.createContext(sandbox);
	vm.runInContext(src, sandbox, { filename: "app.js" });
	return { sandbox, els, el, frames, fetches, alerts, winListeners, docListeners, wsInstances };
}

const flush = async () => { for (let i = 0; i < 6; i++) await new Promise((r) => setImmediate(r)); };

/* ---- checks ---- */
let failures = 0;
const record = (id, name, pass, detail) => {
	if (!pass) failures++;
	console.log(`${pass ? "PASS" : "FAIL"}  ${id}  ${name}${detail ? "  :: " + detail : ""}`);
};

const T = "AbC, 09!~ def";
const capsEvent = () => ({
	key: "CapsLock", code: "CapsLock", keyCode: 20, repeat: false,
	ctrlKey: false, shiftKey: false, altKey: false, location: 0,
	target: { tagName: "BODY" }, preventDefault() {},
});

async function typeTextRun(capsOn) {
	const H = build(SRC);
	await flush();
	if (capsOn) H.winListeners.keydown(capsEvent()); // toggles client capsOn + sends HID 20
	await H.sandbox.typeText(T);
	return simulate(H.frames);
}

(async () => {
	/* A. typeText case/digit encoding must round-trip with caps off and on. */
	const a1 = await typeTextRun(false);
	record("A1", "typeText round-trip, caps off", a1 === T, JSON.stringify(a1));
	const a2 = await typeTextRun(true);
	record("A2", "typeText round-trip, caps on", a2 === T, JSON.stringify(a2));

	/* B. isoMounted() follows /api/status, never the DOM placeholder. */
	const H0 = build(SRC);
	await flush();
	record("B1", "empty iso_file -> unmounted before any DOM state",
		H0.sandbox.isoMounted() === false);

	const H1 = build(SRC, { iso_file: "/mnt/iso/Foo.iso" });
	await flush();
	record("B2", "mounted iso_file -> mounted, label Unmount",
		H1.sandbox.isoMounted() === true && H1.el("iso-switch-label").textContent === "Unmount",
		`label=${H1.el("iso-switch-label").textContent}`);

	const H2 = build(SRC, { iso_file: "" });
	await flush();
	H2.el("iso-current").textContent = "—"; // stale placeholder must not matter
	record("B3", "placeholder text cannot fake a mount",
		H2.sandbox.isoMounted() === false);

	/* C. URL sinks */
	const HC = build(SRC);
	await flush();
	const su = HC.sandbox.streamURL();
	record("C1", "streamURL shape: numeric stamp + alphanumeric cid",
		/^\/api\/video\/stream\?_=\d+&cid=[a-z0-9]*$/.test(su), su);

	const statusUrl = HC.fetches.find((f) => f.url.startsWith("/api/status?cid="));
	const cid = statusUrl ? statusUrl.url.split("cid=")[1] : null;
	record("C2", "myCID in status query is [a-z0-9]{0,8}", cid !== null && /^[a-z0-9]{0,8}$/.test(cid), String(cid));

	record("C3", "video.src set from streamURL at load",
		/^\/api\/video\/stream\?_=\d+&cid=[a-z0-9]*$/.test(HC.el("video").src), HC.el("video").src);

	console.log(failures === 0 ? "console checks: ok" : `console checks: ${failures} failure(s)`);
	process.exit(failures === 0 ? 0 : 1);
})();