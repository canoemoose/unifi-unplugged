// Everything on the page that can be wrong without a browser: colours, words,
// numbers, ages, and what the bar at the bottom says. Nothing here touches the
// page itself, so all of it is tested on its own.

// ---- VLAN colours ----

// A VLAN has the same colour on every page and every router, because it is
// worked out from its number. White text can be read on all of them.
var PALETTE = ['#2563eb', '#c2410c', '#7c3aed', '#0f766e', '#be185d', '#4d7c0f', '#92400e', '#0369a1'];
var GREY = '#64748b';

function vlanColour(vlan, untagged) {
	if (!vlan || vlan === untagged)
		return GREY;
	// 10, 20, 30 and so on are what people use, and must not share colours.
	while (vlan % 10 === 0)
		vlan /= 10;
	return PALETTE[(vlan - 1) % PALETTE.length];
}

function untaggedVLAN(networks) {
	var n = networks.find(function (n) { return !n.tagged; });
	return n ? n.vlan : 1;
}

// A trunk is grey, like the untagged network it carries.
function portColour(p, networks) {
	return p.mode === 'access' ? vlanColour(p.vlan, untaggedVLAN(networks)) : GREY;
}

// ---- replies ----

function list(x) {
	return Array.isArray(x) ? x : [];
}

var READS = ['status', 'switch', 'settings', 'snapshots', 'firmware'];

// An empty reply becomes [] in GL's Lua and 0 in LuCI, so from a command both mean
// that it worked. Missing parts must not stop the page either, so every reply is put in
// order here before anything reads it.
function tidy(method, r) {
	if ((r === 0 || Array.isArray(r) && !r.length) && READS.indexOf(method) < 0)
		return {};
	if (!r || typeof r !== 'object' || Array.isArray(r))
		return { error: 'controller not responding', down: true };
	if (r.error)
		return r;
	if (method === 'status') {
		r.networks = list(r.networks);
		r.problems = list(r.problems);
		r.switches = list(r.switches);
		r.misplaced = list(r.misplaced);
		r.switches.forEach(tidySwitch);
	} else if (method === 'switch') {
		tidySwitch(r.switch);
		r.cautions = list(r.cautions);
		r.firmware = list(r.firmware);
		r.untested = list(r.untested);
		r.vlans.networks = list(r.vlans.networks);
		r.vlans.problems = list(r.vlans.problems);
		if (r.staged)
			r.staged.changes = list(r.staged.changes);
	} else if (method === 'snapshots') {
		r.snapshots = list(r.snapshots);
		r.snapshots.forEach(function (s) { s.changes = list(s.changes); });
	} else if (method === 'firmware') {
		r.models = list(r.models);
		r.models.forEach(function (m) { m.releases = list(m.releases); });
	} else if (method === 'settings') {
		r.saved = r.saved || {};
		r.saved.list = list(r.saved.list);
		r.vlans.networks = list(r.vlans.networks);
		r.vlans.problems = list(r.vlans.problems);
	}
	return r;
}

function tidySwitch(s) {
	s.warnings = list(s.warnings);
	s.ports = list(s.ports);
	s.ports.forEach(function (p) {
		p.connected = p.connected || { kind: 'none', count: 0 };
		p.connected.devices = list(p.connected.devices);
	});
}

// ---- where in the page ----

function parsePath(path) {
	var m = /^(switch|snapshots)\/([0-9a-f]{2}(?::[0-9a-f]{2}){5})$/.exec(path || '');
	if (m)
		return { name: m[1], mac: m[2] };
	if (path === 'snapshots' || path === 'settings')
		return { name: path, mac: '' };
	return { name: 'switches', mac: '' };
}

// ---- words and numbers ----

function plural(n, one, many) {
	return n + ' ' + (n === 1 ? one : many || one + 's');
}

// The daemon's messages begin in lower case and have no full stop.
function sentence(s) {
	s = String(s || '').trim();
	if (!s)
		return '';
	s = s.charAt(0).toUpperCase() + s.slice(1);
	return /\. [A-Z]/.test(s) && !/[.!?]$/.test(s) ? s + '.' : s;
}

function size(bytes) {
	var units = ['B', 'kB', 'MB', 'GB', 'TB', 'PB'], i = 0;
	bytes = Number(bytes) || 0;
	while (bytes >= 999.5 && i < units.length - 1) {
		bytes /= 1000;
		i++;
	}
	return (i === 0 || bytes >= 99.95 ? Math.round(bytes) : bytes.toFixed(1)) + ' ' + units[i];
}

function duration(seconds) {
	var s = Math.max(0, Math.floor(seconds));
	var d = Math.floor(s / 86400), h = Math.floor(s % 86400 / 3600), m = Math.floor(s % 3600 / 60);
	if (d)
		return d + 'd' + (h ? ' ' + h + 'h' : '');
	if (h)
		return h + 'h' + (m ? ' ' + m + 'm' : '');
	return m ? m + 'm' : s + 's';
}

function ago(seconds) {
	if (seconds < 0)
		return 'not since router boot';
	return seconds < 1 ? 'just now' : duration(seconds) + ' ago';
}

function speedText(p, short) {
	if (!p.up)
		return short ? '-' : 'Link down';
	if (!p.speed)
		return short ? 'Up' : 'Link up';
	var g = p.speed >= 1000, n = g ? p.speed / 1000 : p.speed;
	return short ? n + (g ? 'G' : 'M') : n + (g ? ' Gbit/s' : ' Mbit/s') + (p.full_duplex ? '' : ', half duplex');
}

function when(unix) {
	return new Date(unix * 1000).toLocaleString('en-GB', { day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit' });
}

function modelName(model) {
	return model === 'USMINI' ? 'USW-Flex-Mini' : model;
}

function findNetwork(networks, vlan) {
	return networks.find(function (n) { return n.vlan === vlan; });
}

function networkLabel(n) {
	return n.name ? n.name + ' \u00b7 VLAN ' + n.vlan : 'VLAN ' + n.vlan;
}

function vlanLabel(networks, vlan) {
	return networkLabel(findNetwork(networks, vlan) || { vlan: vlan });
}

function portName(p) {
	return p.name ? 'Port ' + p.port + ' (' + p.name + ')' : 'Port ' + p.port;
}

var TRUNK = 'VLAN 1 untagged, all others tagged';

// What mirroring means for one port, or ''.
function mirrorNote(mirror, port) {
	if (!mirror)
		return '';
	return mirror.source === port ? 'Copied to port ' + mirror.dest : mirror.dest === port ? 'Copy of port ' + mirror.source : '';
}

function portSummary(p, networks) {
	var s = p.mode === 'access' ? 'ACCESS \u00b7 ' + vlanLabel(networks, p.vlan) : 'TRUNK \u00b7 all VLANs';
	return (p.enabled ? '' : 'OFF \u00b7 ') + s + (p.isolated ? ' \u00b7 isolated' : '');
}

function deviceName(d) {
	return d.name || d.ip || d.mac;
}

// What is plugged in, in one line.
function connectedText(c) {
	switch (c.kind) {
	case 'router':
		return (c.name || 'Router') + ' (router)';
	case 'switch':
		return (c.name || c.mac) + ' (switch)';
	case 'devices':
		if (c.devices.length)
			return deviceName(c.devices[0]) + (c.count > 1 ? ' +' + (c.count - 1) + ' more' : '');
		return plural(c.count, 'device');
	}
	return 'Nothing';
}

function reasonText(s) {
	return s.name || sentence(s.reason).replace(/\.$/, '');
}

// ---- switches ----

function groupSwitches(switches) {
	return {
		waiting: switches.filter(function (s) { return !s.adopted; }),
		adopted: switches.filter(function (s) { return s.adopted; })
	};
}

function overviewLine(switches) {
	var g = groupSwitches(switches), out = [g.adopted.length + ' adopted'];
	var off = g.adopted.filter(function (s) { return !s.online; }).length;
	var wait = g.waiting.filter(function (s) { return s.state === 'waiting'; }).length;
	if (off)
		out.push(off + ' offline');
	if (wait)
		out.push(wait + ' waiting for adoption');
	return out.join(' \u00b7 ');
}

// The word beside a switch's name. down is set when the daemon is not
// answering, and then nothing is known.
function pill(s, down) {
	if (down)
		return { kind: 'off', text: 'Unknown' };
	if (s.state === 'other key')
		return { kind: 'bad', text: 'Other controller' };
	if (s.resetting)
		return { kind: 'busy', text: 'Resetting...' };
	if (isUpgrading(s))
		return { kind: 'busy', text: 'Updating...' };
	if (!s.online)
		return { kind: 'off', text: 'Offline' };
	if (s.rebooting)
		return { kind: 'busy', text: 'Restarting...' };
	switch (s.state) {
	case 'waiting':
		return { kind: 'busy', text: 'Waiting for adoption' };
	case 'adopting':
	case 'provisioning':
		return { kind: 'busy', text: 'Adopting...' };
	case 'sending':
		return { kind: 'busy', text: 'Sending...' };
	case 'failed':
		return { kind: 'bad', text: 'Not confirmed' };
	}
	return { kind: 'good', text: 'Online' };
}

// The small print under a switch's name.
function switchLine(s, down) {
	var out = [modelName(s.model)];
	if (s.ip)
		out.push(s.ip);
	if (s.firmware)
		out.push('firmware ' + s.firmware);
	if (!down) {
		if (s.online && s.uptime >= 0)
			out.push('up ' + duration(s.uptime));
		out.push((s.online ? 'checked in ' : 'last seen ') + ago(s.seconds_ago));
	}
	return out.join(' \u00b7 ');
}

// Something is under way, so ask more often.
function inProgress(s) {
	return !!(s.rebooting || s.resetting || isUpgrading(s) || s.locate_pending || s.led_pending || s.change === 'waiting' || s.change === 'sent' ||
		s.online && (s.state === 'adopting' || s.state === 'provisioning' || s.state === 'sending'));
}

function locateLabel(s, busy) {
	if (busy || s.locate_pending)
		return s.locating ? 'Stopping...' : 'Starting...';
	return s.locating ? 'Stop locating' : 'Locate';
}

function ledLabel(s, busy) {
	return busy || s.led_pending ? 'LED: sending...' : 'LED';
}

// ---- one switch ----

// The settings as they would be with the staged edits.
function edited(view) {
	return view.staged ? view.staged.config : view.config;
}

// The ports with edits that are not applied, for the amber outline.
function changedPorts(view) {
	if (!view.staged)
		return [];
	var was = view.config, now = view.staged.config, out = [];
	now.ports.forEach(function (p, i) {
		var o = was.ports[i];
		if (p.name !== o.name || p.mode !== o.mode || (p.vlan || 0) !== (o.vlan || 0) || !p.manual !== !o.manual || p.enabled !== o.enabled || p.isolated !== o.isolated)
			out.push(p.port);
	});
	var a = was.mirror || {}, b = now.mirror || {};
	if (a.source !== b.source || a.dest !== b.dest)
		[a.dest, b.dest].forEach(function (d) {
			if (d && out.indexOf(d) < 0)
				out.push(d);
		});
	return out;
}

// A switch that is being adopted, or is getting its saved settings again. One
// that is offline can be edited, to apply later.
function isSettling(s) {
	return s.resetting || isUpgrading(s) || s.online && !s.led_pending && !isSending(s) && ['adopting', 'provisioning', 'sending'].indexOf(s.state) >= 0;
}

function isSending(s) {
	return s.change === 'waiting' || s.change === 'sent';
}

// Which controls can be used, and why not. The daemon refuses the same things.
function portLock(view, port) {
	if (isSending(view.switch) || isSettling(view.switch))
		return { name: true, all: true, why: '' };
	if (port === view.switch.mgmt_port)
		return { name: false, all: true, why: 'Uplink: locked to trunk' };
	return { name: false, all: view.vlans.problems.some(function (p) { return p.blocks; }), why: '' };
}

var OTHER = 'other';

// Whether the VLAN of a port is missing from the router: 'manual' if it was typed
// in as such, 'gone' if it used to be there.
function missingVLAN(vlans, p) {
	if (p.mode !== 'access' || vlans.layout === 'unknown' || findNetwork(vlans.networks, p.vlan))
		return '';
	return p.manual ? 'manual' : 'gone';
}

// The choices for an access port. One the router no longer has stays in the
// list, so the page shows what the switch really does.
function vlanChoices(networks, current, manual) {
	var out = networks.map(function (n) { return { vlan: n.vlan, text: networkLabel(n) }; });
	if (current && !findNetwork(networks, current))
		out.push({ vlan: current, text: 'VLAN ' + current + (manual ? ' (manual)' : '') });
	out.push({ vlan: OTHER, text: 'Other...' });
	return out;
}

// With no list to choose from, the number has to be typed.
function typeVLAN(vlans) {
	return vlans.layout === 'unknown';
}

function parseVLAN(text) {
	var n = /^\d{1,4}$/.test(text.trim()) ? Number(text) : 0;
	return n >= 1 && n <= 4094 ? n : 0;
}

// The bar with the unsaved changes. seen is set when this page watched the last
// change go out, so that an old success is not announced again.
function bar(view, seen, busy) {
	var s = view.switch, n = view.staged ? view.staged.changes.length : 0;
	var changes = n ? view.staged.changes : [];
	var count = plural(n, 'unsaved change');
	if (busy === 'apply' || s.change === 'waiting')
		return { kind: 'busy', text: 'Sending at next check-in (up to 10 s)', changes: changes };
	if (s.change === 'sent')
		return { kind: 'busy', text: 'Sent, awaiting confirmation', changes: changes };
	if (view.staged && view.staged.moved)
		return { kind: 'bad', text: 'Config changed since edits began. Discard and redo.', changes: changes, discard: true };
	if (n && s.change === 'dropped')
		return { kind: 'bad', text: 'Not applied: no check-in from switch \u00b7 ' + count, changes: changes, discard: true, apply: s.online ? 'Try again' : '', offline: !s.online };
	if (n)
		return { kind: 'edit', text: count, changes: changes, discard: true, apply: s.online ? 'Apply' : '', offline: !s.online };
	if (s.change === 'failed' || s.state === 'failed')
		return { kind: 'bad', text: 'Not confirmed by switch', changes: [], apply: s.online ? 'Retry' : '', offline: !s.online };
	if (s.change === 'applied' && seen)
		return { kind: 'good', text: '\u2713 Applied', changes: [] };
	return null;
}

// Warnings that the bar does not already give.
function otherWarnings(view) {
	return view.switch.warnings.filter(function (w) {
		return !/^last change dropped/.test(w) && !/did not confirm last change/.test(w);
	});
}

// ---- the router ----

// Where VLANs are set up. On GL firmware people are never sent to LuCI's page,
// even when they are using LuCI.
function vlanPlace(kind, gl) {
	if (kind === 'gl')
		return { text: 'Network \u203a LAN', fix: 'Network \u203a LAN and Network \u203a Ethernet Port', link: true };
	if (gl)
		return { text: 'GL.iNet pages, Network \u203a LAN', fix: 'GL.iNet pages, Network \u203a LAN and Network \u203a Ethernet Port', link: false };
	return { text: 'Network \u203a Interfaces', fix: 'Network \u203a Interfaces \u203a Devices', link: true };
}

function problemText(p, place) {
	var s = sentence(p.text), more = s + (/\.$/.test(s) ? ' ' : '. ');
	if (p.blocks)
		return more + 'Port config locked until fixed in ' + place.fix + '.';
	return more + 'VLANs configured in ' + place.fix + '.';
}

function layoutNote(gl, layout) {
	return gl && ['bridge-vlan', '8021q', 'swconfig'].indexOf(layout) >= 0 ?
		'VLANs configured in LuCI, not shown in GL.iNet pages' : '';
}

function noOtherVLANs(table) {
	return table.problems.some(function (p) { return p.code === 'none-tagged'; });
}

// The banner, if the router's clock was never set and is out by over 2 minutes.
function clockBanner(clock, now) {
	if (!clock || clock.state !== 'unset' || Math.abs(clock.time - now) <= 120)
		return '';
	return 'Router: ' + when(clock.time) + ', this device: ' + when(now) + '.';
}

function clockText(state) {
	return {
		ntp: 'Synced by NTP',
		browser: 'Set from browser'
	}[state] || 'Not set since boot';
}

// The daemon says which confirmation is needed. This is the way back.
function confirmText(error) {
	return sentence(String(error).replace(/^confirmation needed: /, ''));
}

function isUpgrading(s) {
	return !!s.upgrade && ['waiting', 'sent', 'fetched'].indexOf(s.upgrade.step) >= 0;
}

function upgradeText(u) {
	return 'Installing firmware ' + u.version + ': ' + {
		waiting: 'sending at next check-in',
		sent: 'waiting for switch to fetch file',
		fetched: 'file fetched, waiting for restart'
	}[u.step] + '. Do not power off.';
}
