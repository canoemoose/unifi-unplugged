// The page of one switch.

function drawSwitch(A) {
	var v = A.data.switch, s = v.switch, networks = v.vlans.networks, place = vlanPlace(A.host.kind, v.gl);
	var line = layoutNote(v.gl, v.vlans.layout), settling = !A.down && isSettling(s), locked = settling ? ' upg-locked' : '';
	return [
		crumbs(A, s.name),
		settling && h('div', { key: 'settling' }, note('info', s.resetting ? 'Factory reset in progress: config locked' : isUpgrading(s) ? upgradeText(s.upgrade) : 'Provisioning: config locked until complete')),
		h('header', { class: 'upg-switch-top' + locked },
			h('div', { class: 'upg-head' }, h('div', { class: 'upg-who' }, nameField(A, s, 'h2'), status(pill(s, A.down))), drawActions(A, s)),
			h('div', { class: 'upg-under upg-weak' }, switchLine(s, A.down))),
		drawLost(A, s),
		drawProblems(A, v.vlans, v.gl),
		otherWarnings(v).map(function (w, i) { return h('div', { key: 'w' + i }, note('edit', sentence(w))); }),
		h('section', { key: 'ports', class: 'upg-card' + locked },
			h('div', { class: 'upg-title' }, h('h3', null, 'Ports'), legend(networks), h('span', { class: 'upg-grow' }),
				h('span', { class: 'upg-weak' }, noOtherVLANs(v.vlans) ? 'Add VLANs: ' : 'VLANs: ',
					place.link ? h('a', { class: 'upg-link', href: A.host.vlanLink }, place.text) : place.text)),
			line && h('p', { class: 'upg-weak' }, line),
			A.narrow ? h('div', { key: 'rows', class: 'upg-rows' }, edited(v).ports.map(function (p) { return drawRow(A, v, p); }), drawMirrorRow(A, v)) :
				h('div', { key: 'cards', class: 'upg-ports' }, edited(v).ports.map(function (p) { return drawPort(A, v, p); })),
			!A.narrow && h('div', { key: 'mirror', class: 'upg-mirror' }, h('h4', null, 'Port mirroring'), drawMirror(A, v))),
		!A.narrow && drawTable(A, s),
		drawBar(A, v)
	];
}

function drawActions(A, s) {
	var busy = s.rebooting || isSettling(s) || A.busy.reboot || A.busy.reset || A.busy.upgrade || A.busy['forget ' + s.mac] || A.down;
	var ask = function (kind) {
		return function () { A.set({ menu: '', dialog: { kind: kind, mac: s.mac, name: s.name, now: s.firmware, offline: !s.online } }); };
	};
	var snaps = function (kind) { return button('Snapshots', function () { A.go('snapshots/' + s.mac); }, { kind: kind }); };
	return h('div', { class: 'upg-buttons' },
		locateButton(A, s),
		ledSwitch(A, s),
		!A.narrow && snaps(),
		menu(A, 'actions', 'More actions', [
			A.narrow && snaps('item'),
			button(s.rebooting || A.busy.reboot ? 'Restarting...' : 'Reboot...', ask('reboot'), { kind: 'item', disabled: busy || !s.online }),
			button('Firmware...', ask('install'), { kind: 'item', disabled: busy || !s.online }),
			h('hr'),
			button('Factory reset...', ask('reset'), { kind: 'item upg-wipe', disabled: busy || !s.online }),
			button('Forget...', ask('forget'), { kind: 'item upg-wipe', disabled: busy })
		], '', 'upg-list'));
}

// The LED is a setting and not something to do, so it looks like one.
function ledSwitch(A, s) {
	var on = 'led' in A.draft ? A.draft.led : s.led;
	return h('button', {
		type: 'button', class: 'upg-btn upg-switch', role: 'switch', 'aria-checked': String(!!on),
		disabled: !!(A.busy.led || s.led_pending || !s.online || isSettling(s) || A.down),
		onclick: function () {
			A.draft.led = !on;
			A.act('led', 'led', { mac: s.mac, on: !on });
		}
	}, ledLabel(s, A.busy.led), h('i', { class: 'upg-track' + (on ? ' upg-track-on' : '') }));
}

// menu is a "..." button that opens a small box. It has a border where it stands
// beside other buttons, and none in the corner of a port's card.
function menu(A, name, label, kids, kind, look) {
	var open = A.menu === name;
	return h('span', { class: 'upg-menu' },
		button('\u22ef', function () { A.set({ menu: open ? '' : name }); }, { kind: kind, label: label, expanded: String(open) }),
		open && h('div', { class: 'upg-pop ' + (look || '') }, kids));
}

// ---- the parts of a port, used by the cards and the phone's rows ----

function livePort(s, port) {
	return s.ports.find(function (p) { return p.port === port; }) || { port: port, up: false, connected: { kind: 'none', count: 0, devices: [] }, unknown: true };
}

// On the phone it is an ordinary field with a label, in the row that is open.
function portNameField(A, p, lock) {
	var key = 'pname ' + p.port, o = {
		key: key, label: 'Name of port ' + p.port, placeholder: 'Port ' + p.port, disabled: lock.name || A.down,
		value: key in A.draft ? A.draft[key] : p.name, cancel: A.draw,
		save: function (text) {
			A.draft[key] = text;
			A.stage(key, { port: p.port, name: text });
		}
	};
	return A.narrow ? textField(o) : nameText(A, o);
}

function modeButtons(A, p, lock) {
	var key = 'mode ' + p.port, busy = A.busy[key];
	return h('div', { class: 'upg-modes', role: 'group', 'aria-label': 'Mode of port ' + p.port }, ['access', 'trunk'].map(function (m) {
		return button(m.toUpperCase(), function () {
			if (p.mode !== m)
				A.stage(key, { port: p.port, mode: m });
		}, { kind: p.mode === m ? 'on' : 'mode', disabled: lock.all || busy || A.down, pressed: String(p.mode === m) });
	}));
}

function vlanField(A, v, p, lock) {
	if (p.mode !== 'access')
		return h('p', { key: 'trunk', class: 'upg-weak' }, TRUNK);
	var key = 'vlan ' + p.port, name = 'VLAN of port ' + p.port, off = lock.all || A.down, drafted = key in A.draft;
	var value = drafted ? A.draft[key].vlan : p.vlan, manual = drafted ? A.draft[key].manual : p.manual;
	var typing = A.edit === key, missing = missingVLAN(v.vlans, p);
	var save = function (n, typed) {
		A.draft[key] = { vlan: n, manual: typed };
		A.stage(key, typed ? { port: p.port, vlan: n, manual: true } : { port: p.port, vlan: n });
	};
	return h('label', { key: 'access' },
		h('span', { class: 'upg-label' }, 'VLAN', missing && h('span', { class: missing === 'gone' ? 'upg-amber' : '', title: 'No gateway or DHCP' },
			missing === 'gone' ? 'no longer on router' : A.narrow ? 'not on router: no gateway or DHCP' : 'not on router')),
		typing || typeVLAN(v.vlans) ?
		textField({ key: 'n', label: name, value: typing ? '' : value, placeholder: 'VLAN ID', max: 4, inputmode: 'numeric', disabled: off,
			onmount: typing && function (el) { el.focus(); },
			cancel: function () {
				A.edit = typing ? '' : A.edit;
				A.draw();
			},
			save: function (text) {
				A.edit = typing ? '' : A.edit;
				if (parseVLAN(text))
					save(parseVLAN(text), true);
				else
					A.set({ notice: { kind: 'bad', text: 'VLAN ID must be 1 to 4094' } });
			} }) :
		choice({ label: name, value: value, disabled: off, closed: A.draw,
			save: function (x) {
				if (x === OTHER)
					A.set({ edit: key });
				else
					save(Number(x), !!manual && Number(x) === value);
			},
			options: vlanChoices(v.vlans.networks, value, manual).map(function (c) { return { value: c.vlan, text: c.text }; }) }));
}

function portSwitches(A, p, lock) {
	var off = { disabled: lock.all || A.down };
	return [
		checkbox('Port on', null, p.enabled, { disabled: off.disabled || A.busy['on ' + p.port], save: function (x) { A.stage('on ' + p.port, { port: p.port, enabled: x }); } }),
		checkbox('Isolate', 'Blocks traffic to other isolated ports', p.isolated,
			{ disabled: off.disabled || A.busy['iso ' + p.port], save: function (x) { A.stage('iso ' + p.port, { port: p.port, isolated: x }); } })
	];
}

function portCautions(v, port) {
	return v.cautions.filter(function (c) { return c.port === port; }).map(function (c, i) {
		return h('p', { key: 'c' + i, class: 'upg-amber' }, c.text);
	});
}

function light(live) {
	return h('span', { class: 'upg-light' }, h('i', { class: 'upg-dot ' + (live.up ? 'upg-up' : '') }), live.unknown ? 'Unknown' : speedText(live, true));
}

function drawPort(A, v, p) {
	var lock = portLock(v, p.port), live = livePort(v.switch, p.port), changed = changedPorts(v).indexOf(p.port) >= 0;
	var copy = mirrorNote(edited(v).mirror, p.port);
	return h('div', { key: p.port, class: 'upg-port' + (copy ? ' upg-copy' : '') + (changed ? ' upg-changed' : '') },
		h('div', { class: 'upg-port-top' }, h('span', { class: 'upg-grow' }, 'PORT ' + p.port), light(live),
			p.port !== v.switch.mgmt_port && menu(A, 'port ' + p.port, 'More for port ' + p.port, portSwitches(A, p, lock), 'plain')),
		h('div', { class: 'upg-stripe', style: 'background:' + portColour(p, v.vlans.networks) }),
		portNameField(A, p, lock), modeButtons(A, p, lock), h('div', { class: 'upg-port-vlan' }, vlanField(A, v, p, lock)),
		h('div', { class: 'upg-port-foot' }, !p.enabled && h('span', { class: 'upg-tag' }, 'Off'), p.isolated && h('span', { class: 'upg-tag' }, 'Isolated'), copy && h('span', { class: 'upg-tag upg-tag-on' }, copy),
			lock.why && h('p', { class: 'upg-weak' }, lock.why),
			portCautions(v, p.port)));
}

// ---- the phone's rows ----

function drawRow(A, v, p) {
	var lock = portLock(v, p.port), live = livePort(v.switch, p.port), open = A.row === p.port;
	var changed = changedPorts(v).indexOf(p.port) >= 0, copy = mirrorNote(edited(v).mirror, p.port);
	return h('div', { key: p.port, class: 'upg-row' + (copy ? ' upg-copy' : '') + (changed ? ' upg-changed' : '') },
		h('button', { type: 'button', class: 'upg-row-top', 'aria-expanded': String(open), onclick: function () { A.set({ row: open ? 0 : p.port }); } },
			h('span', { class: 'upg-row-stripe', style: 'background:' + portColour(p, v.vlans.networks) }),
			h('b', { class: 'upg-row-number' }, p.port),
			h('span', { class: 'upg-grow' }, h('b', null, p.name || 'Port ' + p.port),
				h('small', null, portSummary(p, v.vlans.networks), copy && h('span', { class: 'upg-tag upg-tag-on' }, copy)), h('small', null, connectedText(live.connected))),
			light(live), h('span', { class: 'upg-arrow' }, open ? '\u25b4' : '\u25be')),
		open && h('div', { class: 'upg-row-body' },
			h('label', null, 'Name', portNameField(A, p, lock)), modeButtons(A, p, lock), vlanField(A, v, p, lock),
			p.port !== v.switch.mgmt_port && portSwitches(A, p, lock),
			lock.why && h('p', { class: 'upg-weak' }, lock.why),
			portCautions(v, p.port),
			h('h4', null, 'Connected'), connected(A, live, true),
			h('p', { class: 'upg-weak' }, speedText(live) + ' \u00b7 received ' + size(live.rx_bytes) + ' \u00b7 sent ' + size(live.tx_bytes) + ' \u00b7 ' +
				plural(live.errors || 0, 'error') + ' \u00b7 ' + plural(live.drops || 0, 'drop'))));
}

// ---- what is plugged in ----

function connected(A, live, all) {
	var c = live.connected;
	if (c.kind === 'switch' && c.mac)
		return h('p', null, link(c.name || c.mac, function () { A.go('switch/' + c.mac); }), h('span', { class: 'upg-tag' }, 'Switch'));
	if (c.kind === 'router')
		return h('p', null, c.name || 'Router', h('span', { class: 'upg-tag' }, 'Router'));
	if (c.kind !== 'devices' || !c.devices.length)
		return h('p', { class: c.kind === 'none' ? 'upg-weak' : '' }, connectedText(c));
	var open = all || A.list[live.port], show = open ? c.devices : c.devices.slice(0, 1), rest = c.count - show.length;
	return h('div', null,
		show.map(function (d) {
			return h('p', { key: d.mac }, h('span', { class: d.name ? '' : 'upg-nowrap' }, deviceName(d)), d.name && d.ip && [' \u00b7 ', h('span', { class: 'upg-nowrap' }, d.ip)], (d.name || d.ip) && h('small', null, d.mac));
		}),
		c.devices.length > 1 && !all && link(open ? 'Show less' : '+' + (c.count - 1) + ' more', function () {
			A.list[live.port] = !open;
			A.draw();
		}),
		open && rest > 0 && h('p', { class: 'upg-weak' }, 'and ' + rest + ' more'));
}

function drawTable(A, s) {
	return h('section', { key: 'devices', class: 'upg-card' }, h('h3', null, 'Connected devices'),
		!s.ports.length ? h('p', { key: 'none', class: 'upg-weak' }, 'No data yet') :
			h('div', { key: 'table', class: 'upg-scroll' }, h('table', { class: 'upg-devices' },
				h('thead', null, h('tr', null, ['Port', 'Link', 'Connected', 'Received', 'Sent', 'Errors', 'Drops'].map(function (t, i) {
					return h('th', { key: t, class: i > 2 ? 'upg-right' : '' }, t);
				}))),
				h('tbody', null, s.ports.map(function (p) {
					return h('tr', { key: p.port }, h('td', null, h('b', null, p.port)), h('td', null, speedText(p)), h('td', null, connected(A, p)),
						h('td', { class: 'upg-right' }, size(p.rx_bytes)), h('td', { class: 'upg-right' }, size(p.tx_bytes)),
						h('td', { class: 'upg-right' + (p.errors ? ' upg-red' : '') }, p.errors), h('td', { class: 'upg-right' }, p.drops));
				})))));
}

// ---- mirroring ----

// A copy needs both ports, so a first choice waits here until the other is made.
function drawMirror(A, v) {
	var c = edited(v), saved = c.mirror || { source: 0, dest: 0 }, m = A.mirror || saved;
	var lock = isSending(v.switch) || isSettling(v.switch) || v.vlans.problems.some(function (p) { return p.blocks; }) || A.busy.mirror || !!A.down;
	var pick = function (source, dest) {
		if (source === dest)
			dest = 0;
		A.mirror = { source: source, dest: dest };
		if (source && dest || !source && saved.source)
			A.stage('mirror', { mirror: { source: source, dest: source ? dest : 0 } }).then(function () { A.set({ mirror: null }); });
		else
			A.set(source ? {} : { mirror: null });
	};
	var ports = function (not) {
		return c.ports.filter(function (p) { return not.indexOf(p.port) < 0; }).map(function (p) { return { value: p.port, text: portName(p) }; });
	};
	return [
		h('label', null, 'Copy from', choice({ label: 'Copy from', value: m.source, disabled: lock, closed: A.draw,
			options: [{ value: 0, text: 'Off' }].concat(ports([])), save: function (x) { pick(Number(x), m.dest); } })),
		m.source > 0 && h('label', { key: 'dest' }, 'Copy to', choice({ label: 'Copy to', value: m.dest, disabled: lock, closed: A.draw,
			options: [{ value: 0, text: 'Select port', disabled: true }].concat(ports([m.source, v.switch.mgmt_port])),
			save: function (x) { pick(m.source, Number(x)); } }))
	];
}

function drawMirrorRow(A, v) {
	var m = edited(v).mirror, open = A.row === 'mirror';
	return h('div', { key: 'mirror', class: 'upg-row' },
		h('button', { type: 'button', class: 'upg-row-top', 'aria-expanded': String(open), onclick: function () { A.set({ row: open ? 0 : 'mirror' }); } },
			h('span', { class: 'upg-grow' }, h('b', null, 'Port mirroring'), h('small', null, m ? 'Port ' + m.source + ' copied to port ' + m.dest : 'Off')),
			h('span', { class: 'upg-arrow' }, open ? '\u25b4' : '\u25be')),
		open && h('div', { class: 'upg-row-body' }, drawMirror(A, v)));
}

// ---- the bar ----

function drawBar(A, v) {
	var mac = v.switch.mac, b = bar(v, A.seen(mac), A.busy.apply ? 'apply' : '');
	if (!b)
		return null;
	return h('div', { key: 'bar', class: 'upg-bar upg-' + b.kind, role: 'status' },
		b.changes.length > 0 && A.showChanges && h('ul', null, b.changes.map(function (c, i) { return h('li', { key: i }, c.text); })),
		h('div', { class: 'upg-bar-line' },
			h('span', { class: 'upg-grow' }, b.text, b.offline && ' \u00b7 Switch offline'),
			b.changes.length > 0 && button(A.showChanges ? 'Hide \u25be' : 'Show \u25b4', function () { A.set({ showChanges: !A.showChanges }); },
				{ kind: 'plain', expanded: String(A.showChanges), label: A.showChanges ? 'Hide changes' : 'Show changes' }),
			b.discard && button('Discard', function () { A.act('discard', 'discard', { mac: mac }); }, { disabled: A.busy.discard || A.down }),
			b.apply && button(b.apply, function () { A.act('apply', 'apply', { mac: mac, confirm: false }); }, { kind: 'primary', disabled: A.busy.discard || isSettling(v.switch) || A.down })));
}
