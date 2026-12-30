// Runs the finished files, as luci/build.sh makes them, in a stand-in browser
// (jsdom) with a stand-in router. It cannot judge how anything looks.
'use strict';

const { afterEach } = require('node:test');
const { JSDOM } = require('jsdom');
const { execFileSync } = require('node:child_process');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');

const out = fs.mkdtempSync(path.join(os.tmpdir(), 'unplugged-page-'));
process.on('exit', () => fs.rmSync(out, { recursive: true, force: true }));
execFileSync('sh', [path.join(__dirname, '../build.sh'), out]);
const luciFile = fs.readdirSync(out + '/luci').find(f => f.endsWith('.js'));
const luci = fs.readFileSync(`${out}/luci/${luciFile}`, 'utf8');
const gl = fs.readFileSync(`${out}/gl/view.js`, 'utf8');
const version = /var VERSION = '(.*)'/.exec(gl)[1];

const MAC = { a: '00:00:5e:00:53:10', b: '00:00:5e:00:53:11', c: '00:00:5e:00:53:12', d: '00:00:5e:00:53:13' };

// reply reads what the real daemon answered (the Go tests keep these right).
function reply(name) {
	const r = JSON.parse(fs.readFileSync(path.join(__dirname, 'replies', name + '.json'), 'utf8'));
	if (r.version)
		r.version = version;
	return r;
}

// GL's Lua cannot tell an empty list from an empty table, and sends both as a
// list (seen on the router: a command that worked answers []).
function throughLua(x) {
	if (Array.isArray(x))
		return x.map(throughLua);
	if (x && typeof x === 'object') {
		const all = Object.entries(x).map(([k, v]) => [k, throughLua(v)]);
		return all.length ? Object.fromEntries(all) : [];
	}
	return x;
}

// What GL's web server lets through (its oui/rpc.lua): text with other signs in it
// is refused, except in the calls that our validator file lists.
const anyText = [...fs.readFileSync(`${out}/gl/validator.lua`, 'utf8').matchAll(/(\w+) = true/g)].map(m => m[1]);
function glRefuses(method, x) {
	if (anyText.includes(method))
		return false;
	return typeof x === 'string' ? !/^[A-Za-z0-9. \-_:#/]*$/.test(x) : !!x && typeof x === 'object' && Object.values(x).some(v => glRefuses(method, v));
}

const settle = async () => {
	for (let i = 0; i < 12; i++)
		await new Promise(r => setTimeout(r, 0));
};

const windows = [];

// A page that is left open goes on asking, and then the tests never end.
afterEach(() => {
	while (windows.length)
		windows.pop().close();
});

// open starts the page in one of the wrappers. answers gives the reply to each
// method: an object, or a function of its arguments that may throw.
async function open(kind, answers, o = {}) {
	const dom = new JSDOM('<!DOCTYPE html><body></body>', { url: 'http://192.0.2.1/', runScripts: 'outside-only', pretendToBeVisual: true });
	const { window } = dom, { document } = window;
	windows.push(window);
	const p = Object.assign(new Page(), { window, document, calls: [], errors: [], answers: { ...answers } });
	window.addEventListener('error', ev => p.errors.push(ev.error || ev.message));
	const onReject = e => p.errors.push(e);
	process.on('unhandledRejection', onReject);
	window.innerWidth = o.width || 1200;

	const call = async (method, args) => {
		// null and undefined do not survive the trip to the daemon.
		for (const [k, v] of Object.entries(args))
			if (v === null || v === undefined)
				throw new Error(`${method}: ${k} is ${v}`);
		p.calls.push([method, JSON.parse(JSON.stringify(args))]);
		const a = p.answers[method];
		const r = typeof a === 'function' ? await a(args) : a === undefined ? {} : a;
		return JSON.parse(JSON.stringify(r));
	};

	if (kind === 'gl') {
		window.$request = async (what, params) => {
			if (what !== 'call' || params[0] !== 'sid' || params[1] !== 'unifi-unplugged')
				throw new Error('wrong call: ' + JSON.stringify([what, params]));
			if (glRefuses(params[2], params[3]))
				throw new Error('Invalid params');
			return throughLua(await call(params[2], params[3]));
		};
		const component = window.eval(gl);
		const it = { $el: document.createElement(component.render(tag => tag)) };
		document.body.appendChild(it.$el);
		component.mounted.call(it);
		p.close = () => component.beforeDestroy.call(it);
	} else {
		const rpc = { declare: d => {
			if (d.object !== 'unplugged' || !d.reject)
				throw new Error('wrong declaration');
			// LuCI's web server leaves out an empty reply, and then rpc.js gives
			// the status, which is 0.
			return async (...values) => {
				const r = await call(d.method, Object.fromEntries(d.params.map((k, i) => [k, values[i]]).filter(([, v]) => v !== undefined)));
				return Object.keys(r).length ? r : 0;
			};
		} };
		const view = { extend: x => x };
		const L = { url: p => '/cgi-bin/luci/' + p };
		if (o.path)
			window.location.hash = o.path;
		const page = window.eval(`(function (window, document, L, view, rpc) { ${luci}\n})`)(window, document, L, view, rpc);
		document.body.appendChild(page.render());
		p.close = () => {};
	}
	await settle();
	if (kind === 'gl' && o.path) {
		// GL's address belongs to its menu, so go there the way a person does.
		const [name, mac] = o.path.split('/');
		await p.press({ switch: 'Open', snapshots: 'Snapshots', settings: 'Settings' }[name], name === 'switch' ? p.card(mac) : undefined);
	}

	p.end = () => {
		p.close();
		window.close();
		process.off('unhandledRejection', onReject);
		if (p.errors.length)
			throw p.errors[0];
	};
	return p;
}

// What a person can do and see.
class Page {
	text(el) { return (el || this.document.body.querySelector('.upg')).textContent.replace(/\s+/g, ' ').trim(); }
	all(css, el) { return [...(el || this.document).querySelectorAll(css)]; }
	one(css, el) {
		const all = this.all(css, el);
		if (all.length !== 1)
			throw new Error(`${all.length} of ${css}`);
		return all[0];
	}
	button(name, el) {
		return this.all('button, a', el).find(b => b.textContent.trim() === name || b.getAttribute('aria-label') === name);
	}
	field(label, el) { return this.all('input, select', el).find(f => f.getAttribute('aria-label') === label); }
	card(mac) {
		const name = this.answers.status.switches.find(s => s.mac === mac).name;
		return this.all('.upg-cards > *').find(c => c.querySelector('.upg-name-text').textContent === name);
	}
	// edit presses a name and gives the field that comes in its place.
	async edit(label, el) {
		const b = this.all('.upg-name-text', el).find(b => b.getAttribute('aria-label').startsWith(label + ':'));
		b.click();
		await settle();
		const f = this.field(label);
		if (this.document.activeElement !== f)
			throw new Error('the field does not have the focus');
		return f;
	}
	named(label) { return this.all('.upg-name-text').find(b => b.getAttribute('aria-label').startsWith(label + ':')); }
	async press(name, el) {
		const b = this.button(name, el);
		if (!b)
			throw new Error(`there is no button "${name}" in: ${this.text(el)}`);
		if (b.disabled)
			throw new Error(`"${name}" cannot be pressed`);
		b.click();
		await settle();
	}
	async type(f, text) {
		f.focus();
		f.value = text;
		f.dispatchEvent(new this.window.Event('input', { bubbles: true }));
	}
	async leave(f) {
		f.blur();
		await settle();
	}
	async key(f, key) {
		f.dispatchEvent(new this.window.KeyboardEvent('keydown', { key, bubbles: true }));
		await settle();
	}
	async pick(f, value) {
		f.focus();
		f.value = String(value);
		if (f.value !== String(value))
			throw new Error(`${value} is not a choice`);
		f.dispatchEvent(new this.window.Event('change', { bubbles: true }));
		await settle();
	}
	// refresh is what the timer does every few seconds.
	async refresh() {
		this.document.dispatchEvent(new this.window.Event('visibilitychange'));
		await settle();
	}
	sent(method) { return this.calls.filter(c => c[0] === method).map(c => c[1]); }
}

// both runs a test in each wrapper.
function both(test, name, f) {
	for (const kind of ['gl', 'luci'])
		test(`${name} (${kind})`, () => f(kind));
}

module.exports = { MAC, reply, settle, open, both, version, files: { luci, gl, luciFile, out } };
