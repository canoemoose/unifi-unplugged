// The colours, words, numbers and rules in logic.js, on their own.
'use strict';

const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');
const { reply } = require('./harness');

const L = vm.createContext({});
vm.runInContext(fs.readFileSync(path.join(__dirname, '../src/logic.js'), 'utf8'), L);
const same = (got, want) => assert.deepEqual(JSON.parse(JSON.stringify(got)), want);
const view = name => L.tidy('switch', reply('switch-' + name));

test('VLAN colours', () => {
	const common = [10, 20, 30, 40, 50, 60, 70, 80].map(v => L.vlanColour(v, 1));
	assert.equal(new Set(common).size, 8, 'the usual VLANs share a colour');
	assert.equal(L.vlanColour(20, 1), L.vlanColour(20, 99), 'the colour depends on the router');
	assert.equal(L.vlanColour(1, 1), L.GREY);
	assert.equal(L.vlanColour(20, 20), L.GREY);
	assert.equal(L.vlanColour(undefined, 1), L.GREY);
	for (let v = 1; v <= 4094; v++)
		assert.ok(L.vlanColour(v, 0), 'VLAN ' + v);
	const light = c => {
		const [r, g, b] = [1, 3, 5].map(i => parseInt(c.slice(i, i + 2), 16) / 255).map(x => x <= 0.03928 ? x / 12.92 : ((x + 0.055) / 1.055) ** 2.4);
		return 0.2126 * r + 0.7152 * g + 0.0722 * b;
	};
	for (const c of [...common, L.GREY])
		assert.ok(1.05 / (light(c) + 0.05) >= 4.5, `white text on ${c} is hard to read`);
});

test('sizes, times and speeds', () => {
	for (const [n, want] of [[0, '0 B'], [999, '999 B'], [1500, '1.5 kB'], [999960, '1.0 MB'], [310e6, '310 MB'], [41.8e9, '41.8 GB'], [99.96e9, '100 GB'], [undefined, '0 B']])
		assert.equal(L.size(n), want);
	for (const [n, want] of [[0, '0s'], [59, '59s'], [60, '1m'], [3600, '1h'], [7380, '2h 3m'], [273600, '3d 4h'], [86400, '1d']])
		assert.equal(L.duration(n), want);
	assert.equal(L.ago(0), 'just now');
	assert.equal(L.ago(7203), '2h ago');
	assert.match(L.ago(-1), /not since/);
	for (const [p, long, short] of [[{ up: true, speed: 1000, full_duplex: true }, '1 Gbit/s', '1G'], [{ up: true, speed: 100, full_duplex: false }, '100 Mbit/s, half duplex', '100M'],
		[{ up: true, speed: 2500, full_duplex: true }, '2.5 Gbit/s', '2.5G'], [{ up: false, speed: 1000 }, 'Link down', '-'], [{ up: true, speed: 0 }, 'Link up', 'Up']]) {
		assert.equal(L.speedText(p), long);
		assert.equal(L.speedText(p, true), short);
	}
	assert.equal(L.sentence('port 2 is wrong'), 'Port 2 is wrong');
	assert.equal(L.sentence('really?'), 'Really?');
	assert.equal(L.sentence('port 2 is wrong. Retry'), 'Port 2 is wrong. Retry.');
	assert.equal(L.sentence('port 2 on 192.0.2.1'), 'Port 2 on 192.0.2.1');
	assert.equal(L.sentence(undefined), '');
});

test('where in the page', () => {
	const mac = '00:00:5e:00:53:10';
	same(L.parsePath('switch/' + mac), { name: 'switch', mac });
	same(L.parsePath('snapshots/' + mac), { name: 'snapshots', mac });
	same(L.parsePath('snapshots'), { name: 'snapshots', mac: '' });
	same(L.parsePath('settings'), { name: 'settings', mac: '' });
	for (const bad of ['', undefined, 'switch/', 'switch/x', 'switch/' + mac + '/x', 'nonsense', '<b>'])
		same(L.parsePath(bad), { name: 'switches', mac: '' });
});

test('replies are put in order', () => {
	for (const bad of [null, undefined, 'x', [], 3])
		assert.equal(L.tidy('status', bad).down, true);
	same(L.tidy('locate', []), {});
	same(L.tidy('locate', 0), {});
	assert.equal(L.tidy('status', 0).down, true);
	same(L.tidy('locate', { ok: true }), { ok: true });
	assert.equal(L.tidy('locate', null).down, true);
	const r = L.tidy('status', { networks: {}, problems: {}, switches: [{ ports: [{ port: 1 }] }, {}] });
	same(r.networks, []);
	same(r.switches[0].ports[0].connected, { kind: 'none', count: 0, devices: [] });
	same(r.switches[1].warnings, []);
	assert.equal(L.tidy('status', { error: 'no' }).error, 'no');
});

test('VLANs of a port', () => {
	const v = view('staged'), n = v.vlans.networks;
	assert.equal(L.vlanLabel(n, 20), 'show \u00b7 VLAN 20');
	assert.equal(L.vlanLabel(n, 40), 'VLAN 40');
	assert.equal(L.networkLabel({ vlan: 5, name: '' }), 'VLAN 5');
	same(L.vlanChoices(n, 20).map(c => c.vlan), [1, 20, 30, 'other']);
	assert.equal(L.vlanChoices(n, 40, true)[3].text, 'VLAN 40 (manual)');
	const typed = { mode: 'access', vlan: 40, manual: true };
	const gl = { layout: 'gl', networks: n };
	for (const [vlans, p, want] of [[gl, typed, 'manual'], [gl, { ...typed, manual: false }, 'gone'], [gl, { ...typed, vlan: 20 }, ''], [gl, { mode: 'trunk' }, ''], [{ layout: 'unknown', networks: [] }, typed, '']])
		assert.equal(L.missingVLAN(vlans, p), want);
	assert.equal(L.vlanChoices(n, 40)[3].text, 'VLAN 40');
	assert.equal(L.portSummary(v.config.ports[0], n), 'TRUNK \u00b7 all VLANs');
	assert.equal(L.portSummary(v.config.ports[2], n), 'ACCESS \u00b7 lighting \u00b7 VLAN 30 \u00b7 isolated');
	assert.match(L.portSummary(v.config.ports[3], n), /^OFF/);
	for (const [text, want] of [['20', 20], [' 4094 ', 4094], ['4095', 0], ['0', 0], ['', 0], ['2x', 0], ['1e3', 0], ['-1', 0]])
		assert.equal(L.parseVLAN(text), want, text);
});

test('what is plugged in', () => {
	const d = (count, ...devices) => ({ kind: 'devices', count, devices });
	assert.equal(L.connectedText({ kind: 'router', name: 'Mango2' }), 'Mango2 (router)');
	assert.equal(L.connectedText({ kind: 'switch', name: '', mac: 'x' }), 'x (switch)');
	assert.equal(L.connectedText(d(3, { name: 'foh-laptop' })), 'foh-laptop +2 more');
	assert.equal(L.connectedText(d(1, { name: '', ip: '192.0.2.5', mac: 'x' })), '192.0.2.5');
	assert.equal(L.connectedText(d(1, { name: '', ip: '', mac: 'x' })), 'x');
	assert.equal(L.connectedText(d(2)), '2 devices');
	assert.deepEqual([2, 3, 4].map(n => L.mirrorNote({ source: 2, dest: 4 }, n)), ['Copied to port 4', '', 'Copy of port 2']);
	assert.equal(L.mirrorNote(null, 2), '');
	assert.equal(L.connectedText({ kind: 'none' }), 'Nothing');
});

test('the state of a switch', () => {
	const s = o => ({ online: true, state: 'in sync', ...o });
	for (const [o, down, want] of [[{}, '', 'Online'], [{}, 'x', 'Unknown'], [{ online: false }, '', 'Offline'], [{ online: false, rebooting: true }, '', 'Offline'],
		[{ rebooting: true }, '', 'Restarting...'], [{ state: 'sending' }, '', 'Sending...'], [{ state: 'adopting' }, '', 'Adopting...'], [{ state: 'provisioning' }, '', 'Adopting...'],
		[{ state: 'failed' }, '', 'Not confirmed'], [{ state: 'other key' }, '', 'Other controller'], [{ state: 'waiting' }, '', 'Waiting for adoption']])
		assert.equal(L.pill(s(o), down).text, want);
	assert.ok(!L.inProgress(s({})));
	for (const o of [{ rebooting: true }, { locate_pending: true }, { led_pending: true }, { change: 'waiting' }, { change: 'sent' }, { state: 'adopting' }])
		assert.ok(L.inProgress(s(o)), JSON.stringify(o));
	assert.equal(L.locateLabel({ locating: false }, true), 'Starting...');
	assert.equal(L.locateLabel({ locating: true, locate_pending: true }), 'Stopping...');
	assert.equal(L.locateLabel({ locating: true }), 'Stop locating');
	assert.equal(L.ledLabel({ led: true }), 'LED');
	assert.equal(L.ledLabel({ led: true, led_pending: true }), 'LED: sending...');
	assert.equal(L.overviewLine(reply('status').switches), '3 adopted \u00b7 1 offline \u00b7 1 waiting for adoption');
	assert.ok(!L.switchLine({ model: 'USMINI', online: true, uptime: 5, seconds_ago: 1 }, 'down').includes('checked in'), 'an old age is shown as current');
});

test('the bar', () => {
	assert.equal(L.bar(view('new')), null);
	let b = L.bar(view('staged'));
	assert.equal(b.text, '3 unsaved changes');
	assert.ok(b.apply === 'Apply' && b.discard && b.changes.length === 3);
	b = L.bar(view('staged'), false, 'apply');
	assert.ok(b.kind === 'busy' && !b.apply && !b.discard, 'it can be pressed twice');
	assert.equal(L.bar(view('sending')).kind, 'busy');
	assert.equal(L.bar(view('failed')).apply, 'Retry');

	const change = (name, s, staged) => {
		const v = view(name);
		Object.assign(v.switch, s);
		if (staged)
			Object.assign(v.staged, staged);
		return v;
	};
	assert.match(L.bar(change('staged', { change: 'sent' })).text, /^Sent, awaiting/);
	b = L.bar(change('staged', { change: 'dropped' }));
	assert.ok(/^Not applied/.test(b.text) && b.apply === 'Try again');
	b = L.bar(change('staged', { online: false }));
	assert.ok(b.offline && !b.apply && b.discard);
	b = L.bar(change('staged', {}, { moved: true }));
	assert.ok(!b.apply && b.discard);
	assert.equal(L.bar(change('new', { change: 'applied' }), false), null, 'an old success is announced again');
	assert.equal(L.bar(change('new', { change: 'applied' }), true).kind, 'good');
	const v = change('new', { warnings: ['last change dropped, nothing saved: x', 'port 2 uses VLAN 20'] });
	same(L.otherWarnings(v), ['port 2 uses VLAN 20']);
});

test('edits that are not applied', () => {
	same(L.changedPorts(view('staged')), [2, 5, 3]);
	same(L.changedPorts(view('new')), []);
	assert.equal(L.edited(view('staged')).ports[1].vlan, 30);
});

test('locked ports', () => {
	const v = view('staged');
	same([L.portLock(v, 1).all, L.portLock(v, 1).name, L.portLock(v, 2).all], [true, false, false]);
	assert.match(L.portLock(v, 1).why, /Uplink/);
	same([L.portLock(view('blocked'), 2).all, L.portLock(view('blocked'), 2).name], [true, false]);
	assert.equal(L.portLock(view('mixed'), 2).all, false);
	assert.equal(L.portLock(view('sending'), 2).name, true);
	for (const [change, want] of [[{ state: 'adopting' }, true], [{ state: 'provisioning' }, true], [{ state: 'sending' }, true], [{ state: 'in sync' }, false], [{ state: 'failed' }, false],
		[{ state: 'provisioning', online: false }, false], [{ state: 'sending', led_pending: true }, false]])
		assert.equal(L.portLock({ ...v, switch: { ...v.switch, change: '', ...change } }, 2).name, want, JSON.stringify(change));
	assert.ok(L.typeVLAN(view('unknown').vlans) && !L.typeVLAN(view('mixed').vlans));
});

test('where VLANs are set up', () => {
	assert.ok(L.vlanPlace('gl', true).link);
	assert.ok(L.vlanPlace('luci', false).link);
	assert.ok(!L.vlanPlace('luci', true).link, 'LuCI\'s Interfaces page must never be linked on GL firmware');
	const p = view('blocked').vlans.problems[0];
	assert.match(L.problemText(p, L.vlanPlace('gl', true)), /Port config locked.*Ethernet Port\.$/);
	assert.match(L.problemText(p, L.vlanPlace('luci', false)), /Devices\.$/);
	assert.ok(L.layoutNote(true, 'bridge-vlan') && !L.layoutNote(true, 'gl') && !L.layoutNote(false, 'bridge-vlan'));
});

test('the clock', () => {
	assert.equal(L.clockBanner({ state: 'unset', time: 1000 }, 1060), '');
	assert.equal(L.clockBanner({ state: 'ntp', time: 1000 }, 9999), '');
	assert.equal(L.clockBanner(null, 9999), '');
	assert.match(L.clockBanner({ state: 'unset', time: 1000 }, 9999), /this device:/);
	assert.match(L.clockText('ntp'), /NTP/);
	assert.match(L.clockText('unset'), /Not set/);
});

test('the confirm text is the daemon\'s, without its first words', () => {
	assert.match(L.confirmText(reply('needs-confirm').error), /^Port 5 links to switch Flex-B.*rollback\.$/);
});
