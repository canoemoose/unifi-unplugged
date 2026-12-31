// The Switches page, and adopting one.

function drawSwitches(A) {
	var d = A.data.status, g = groupSwitches(d.switches);
	return [
		h('header', null,
			h('h2', null, 'Switches'), h('span', { class: 'upg-weak upg-grow' }, overviewLine(d.switches)),
			h('div', { class: 'upg-buttons' },
				g.adopted.length > 0 && button('Snapshots', function () { A.go('snapshots/' + g.adopted[0].mac); }),
				button('Settings', function () { A.go('settings'); }))),
		d.switches.map(function (s) { return drawLost(A, s); }),
		drawMisplaced(A, d),
		drawProblems(A, d, d.gl),
		g.waiting.length > 0 && h('section', { key: 'waiting', class: 'upg-card upg-waiting' },
			h('h3', null, 'Waiting for adoption'),
			g.waiting.map(function (s) { return drawWaiting(A, s); })),
		g.adopted.length > 0 && h('div', { key: 'cards', class: 'upg-cards' }, g.adopted.map(function (s) { return drawCard(A, s, d.networks); })),
		g.adopted.length > 0 && h('div', { key: 'legend' }, legend(d.networks),
			h('p', { class: 'upg-weak' }, 'T = trunk, dashed = link down')),
		!d.switches.length && h('section', { key: 'none', class: 'upg-card' },
			h('h3', null, 'No switches yet'),
			h('p', null, 'Connect factory-default USW-Flex-Mini to LAN port. Discovery takes up to 1 min.'),
			h('p', { class: 'upg-weak' }, 'Factory reset: hold reset button for 10 s'))
	];
}

function legend(networks) {
	var u = untaggedVLAN(networks);
	return h('div', { class: 'upg-legend' }, networks.map(function (n) {
		return h('span', { key: n.vlan }, swatch(vlanColour(n.vlan, u)), networkLabel(n));
	}));
}

function drawWaiting(A, s) {
	var other = s.state === 'other key', busy = A.busy['adopt ' + s.mac];
	return h('div', { key: s.mac, class: 'upg-wait' },
		h('div', { class: 'upg-grow' },
			h('b', null, s.name), !s.online && status(pill(s, A.down)),
			h('div', { class: 'upg-weak' }, [s.mac, s.ip, s.firmware && 'firmware ' + s.firmware].filter(Boolean).join(' \u00b7 ')),
			other && h('div', { class: 'upg-weak' }, 'Managed by another controller. Factory reset to adopt.'),
			s.has_saved && h('div', { class: 'upg-weak' }, 'Factory default. Saved config restored on adoption.')),
		h('div', { class: 'upg-buttons' },
			s.has_saved && button('Forget...', function () { A.set({ dialog: { kind: 'forget', mac: s.mac, name: s.name, waiting: true } }); }),
			!other && button(busy ? 'Adopting...' : 'Adopt...', function () {
				A.set({ dialog: { kind: 'adopt', mac: s.mac, name: '', copy: '' } });
			}, { kind: 'primary', disabled: busy || !s.online || A.down })));
}

function drawCard(A, s, networks) {
	var warnings = s.warnings;
	return h('section', { key: s.mac, class: 'upg-card' + (s.online ? '' : ' upg-offline') },
		h('div', { class: 'upg-title' }, nameField(A, s, 'h3'), status(pill(s, A.down))),
		s.ports.length > 0 && h('div', { class: 'upg-panel' }, s.ports.map(function (p) { return tile(p, networks); })),
		h('p', { class: 'upg-weak' }, switchLine(s, A.down)),
		s.online && h('p', { class: 'upg-weak' }, plural(s.ports.filter(function (p) { return p.up; }).length, 'link') + ' up \u00b7 ' + plural(s.devices, 'device')),
		s.staged > 0 && h('p', { class: 'upg-amber' }, plural(s.staged, 'unsaved change')),
		warnings.map(function (w, i) { return h('p', { key: 'w' + i, class: 'upg-amber' }, sentence(w)); }),
		h('div', { class: 'upg-buttons' },
			button('Open', function () { A.go('switch/' + s.mac); }, { kind: 'primary' }),
			locateButton(A, s),
			!s.online && button('Forget...', function () { A.set({ dialog: { kind: 'forget', mac: s.mac, name: s.name, offline: true } }); }, { disabled: A.busy['forget ' + s.mac] })));
}

function tile(p, networks) {
	var off = !p.enabled, kind = off ? ' upg-tile-off' : p.up ? '' : ' upg-tile-down';
	return h('span', {
		key: p.port, class: 'upg-tile' + kind, title: portName(p) + ': ' + portSummary(p, networks) + ', ' + speedText(p),
		style: off ? null : (p.up ? 'background:' : 'border-color:') + portColour(p, networks)
	}, p.port + (off ? ' off' : p.mode === 'trunk' ? '\u00b7T' : ''));
}

// The name is saved as soon as it is changed. It is only kept on the router.
function nameField(A, s, size) {
	var key = 'name ' + s.mac;
	return h('span', { class: 'upg-name upg-name-' + size },
		nameText(A, {
			key: key, label: 'Switch name', max: 32, value: key in A.draft ? A.draft[key] : s.name, disabled: A.down,
			save: function (text) {
				A.draft[key] = text;
				A.act(key, 'rename', { mac: s.mac, name: text }, { done: function () {
					A.saved = s.mac;
					A.root.ownerDocument.defaultView.setTimeout(function () {
						if (A.saved === s.mac)
							A.set({ saved: '' });
					}, 2500);
				} });
			}
		}),
		A.saved === s.mac && h('span', { class: 'upg-green', role: 'status' }, '\u2713 Saved'));
}

function locateButton(A, s) {
	var key = 'locate ' + s.mac, busy = A.busy[key];
	return button(locateLabel(s, busy), function () {
		A.act(key, 'locate', { mac: s.mac, on: !s.locating });
	}, { disabled: busy || s.locate_pending || !s.online || isSettling(s) || A.down, title: 'Flash LED for 2 min', pressed: String(!!s.locating) });
}

function drawAdopt(A, d) {
	var status = A.data.status, all = status ? status.switches : [];
	var s = all.find(function (s) { return s.mac === d.mac; }) || { name: '', has_saved: false };
	var others = groupSwitches(all).adopted;
	var from = function (mac) { return function () { A.set({ dialog: Object.assign({}, d, { copy: mac }) }); }; };
	return {
		title: 'Adopt switch', yes: 'Adopt', wait: !s.online,
		body: [
			h('p', { class: 'upg-weak' }, [modelName(s.model), s.mac, s.ip].filter(Boolean).join(' \u00b7 ')),
			h('label', null, 'Name', h('input', {
				type: 'text', class: 'upg-in', maxlength: 32, placeholder: s.name, value: d.name, autocomplete: 'off',
				oninput: function (ev) { d.name = ev.target.value; }
			})),
			s.has_saved ? h('p', { key: 'saved' }, 'Saved config found, restored on adoption') :
				h('fieldset', { key: 'start' }, h('legend', null, 'Initial config'),
					h('label', { class: 'upg-check' }, h('input', { type: 'radio', name: 'upg-start', checked: !d.copy, onchange: from('') }),
						h('span', null, 'Default: all ports trunk', h('small', null, TRUNK))),
					others.length > 0 && h('label', { class: 'upg-check' },
						h('input', { type: 'radio', name: 'upg-start', checked: !!d.copy, onchange: from((others[0] || {}).mac) }),
						h('span', null, 'Copy from another switch')),
					d.copy && choice({ label: 'Switch to copy', value: d.copy, save: function (mac) { from(mac)(); },
						options: others.map(function (o) { return { value: o.mac, text: o.name }; }) })),
			h('p', { class: 'upg-weak' }, 'Takes about 30 s')
		],
		go: function () {
			var name = d.name.trim();
			A.act('adopt ' + d.mac, 'adopt', { mac: d.mac, name: name || '', copy_from: s.has_saved ? '' : d.copy });
		}
	};
}

// New switches that never check in, because of the VLAN they are on.
function drawMisplaced(A, d) {
	return d.misplaced.map(function (m) {
		var n = findNetwork(d.networks, m.vlan);
		return h('div', { key: 'misplaced ' + m.mac }, note('edit', [h('b', null, 'Possible new switch on wrong VLAN: '),
			(n ? networkLabel(n) : 'VLAN ' + m.vlan) + ', ' + (m.switch ? 'switch ' + m.name + ' port ' + m.port : m.mac) + '. Move to trunk port to adopt.'],
		m.switch && button('Open switch ' + m.name, function () { A.go('switch/' + m.switch); })));
	});
}
