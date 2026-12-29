// The Settings page.

function drawSettings(A) {
	var s = A.data.settings, clock = A.clock(), place = vlanPlace(A.host.kind, s.gl), line = layoutNote(s.gl, s.vlans.layout);
	return [
		crumbs(A, 'Settings'),
		h('header', null, h('h2', null, 'Settings')),
		h('section', { key: 'clock', class: 'upg-card' }, h('h3', null, 'Router clock'),
			h('p', null, when(clock.time) + '. ' + clockText(clock.state)),
			clock.state === 'ntp' ? h('p', { key: 'ntp', class: 'upg-weak' }, 'It keeps itself right while the router has internet.') :
				h('p', { key: 'set', class: 'upg-weak' }, 'It is only used for snapshot times and the log. The router forgets it when it loses power.'),
			clock.state !== 'ntp' && h('div', { class: 'upg-buttons' }, setClockButton(A))),
		h('section', { key: 'vlans', class: 'upg-card' },
			h('div', { class: 'upg-title' }, h('h3', null, 'VLANs on the router'), h('span', { class: 'upg-grow' }), place.link && vlanLink(A)),
			drawProblems(A, s.vlans.problems, s.gl),
			line && h('p', { class: 'upg-weak' }, line),
			s.vlans.networks.length > 0 && h('table', null,
				h('thead', null, h('tr', null, ['VLAN', 'Name', 'Subnet', 'To the switches'].map(function (t) { return h('th', { key: t }, t); }))),
				h('tbody', null, s.vlans.networks.map(function (n) {
					return h('tr', { key: n.vlan }, h('td', null, swatch(vlanColour(n.vlan, untaggedVLAN(s.vlans.networks))), n.vlan), h('td', null, n.name || '-'),
						h('td', null, n.subnet || '-'), h('td', null, n.tagged ? 'Tagged' : 'Untagged'));
				}))),
			h('p', { class: 'upg-weak' }, 'They are set up in ' + place.text + (s.vlans.port ? ', and reach the switches through the port \u201c' + s.vlans.port + '\u201d.' : '.'))),
		h('section', { key: 'address', class: 'upg-card' }, h('h3', null, 'How switches reach the router'),
			facts([['Address', s.inform_url], ['Network', s.interface], ['Listens on', s.listen]]),
			h('p', { class: 'upg-weak' }, 'These cannot be changed here yet, because an adopted switch would not find the router again.')),
		h('section', { key: 'log', class: 'upg-card' }, h('h3', null, 'Log'),
			h('label', null, 'Detail', choice({ label: 'Log detail', value: 'level' in A.draft ? A.draft.level : s.log_level, disabled: A.busy.level || A.down, closed: A.draw,
				options: [['error', 'Errors only'], ['warn', 'Warnings'], ['info', 'Normal'], ['debug', 'Everything']].map(function (x) { return { value: x[0], text: x[1] }; }),
				save: function (x) {
					A.draft.level = x;
					A.act('level', 'set_log_level', { level: x });
				} })),
			h('p', { class: 'upg-weak' }, 'It goes to the router\u2019s system log. \u201cEverything\u201d fills that quickly, so put it back afterwards.')),
		h('section', { key: 'backup', class: 'upg-card' }, h('h3', null, 'Backup'),
			h('p', null, 'The router\u2019s own backup holds the switch settings, the snapshots and the keys. Keep that file private.')),
		h('p', { class: 'upg-weak' }, 'Version ' + s.version + '. An independent project, not affiliated with, endorsed by or supported by Ubiquiti Inc. UniFi is a trademark of Ubiquiti Inc.')
	];
}

function facts(rows) {
	return h('table', { class: 'upg-facts' }, h('tbody', null, rows.map(function (r) {
		return h('tr', { key: r[0] }, h('th', null, r[0]), h('td', null, r[1] || '-'));
	})));
}
