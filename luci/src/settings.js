// The Settings page.

function drawSettings(A) {
	var s = A.data.settings, clock = A.clock(), place = vlanPlace(A.host.kind, s.gl), line = layoutNote(s.gl, s.vlans.layout);
	return [
		crumbs(A, 'Settings'),
		h('header', null, h('h2', null, 'Settings')),
		h('section', { key: 'clock', class: 'upg-card' }, h('h3', null, 'Router clock'),
			h('p', null, when(clock.time) + ' \u00b7 ' + clockText(clock.state)),
			clock.state !== 'ntp' && h('p', { key: 'set', class: 'upg-weak' }, 'Used for snapshot and log timestamps. Lost on power-off (no RTC).'),
			clock.state !== 'ntp' && h('div', { class: 'upg-buttons' }, setClockButton(A))),
		h('section', { key: 'vlans', class: 'upg-card' },
			h('div', { class: 'upg-title' }, h('h3', null, 'Router VLANs'), h('span', { class: 'upg-grow' }), place.link && vlanLink(A)),
			drawProblems(A, s.vlans.problems, s.gl),
			line && h('p', { class: 'upg-weak' }, line),
			s.vlans.networks.length > 0 && h('table', null,
				h('thead', null, h('tr', null, ['VLAN', 'Name', 'Subnet', 'Uplink port'].map(function (t) { return h('th', { key: t }, t); }))),
				h('tbody', null, s.vlans.networks.map(function (n) {
					return h('tr', { key: n.vlan }, h('td', null, swatch(vlanColour(n.vlan, untaggedVLAN(s.vlans.networks))), n.vlan), h('td', null, n.name || '-'),
						h('td', null, n.subnet || '-'), h('td', null, n.tagged ? 'Tagged' : 'Untagged'));
				}))),
			h('p', { class: 'upg-weak' }, 'Configured in ' + place.text + (s.vlans.port ? '. Uplink port: ' + s.vlans.port + '.' : ''))),
		h('section', { key: 'address', class: 'upg-card' }, h('h3', null, 'Inform address'),
			facts([['URL', s.inform_url], ['Network', s.interface], ['Listens on', s.listen]]),
			h('p', { class: 'upg-weak' }, 'Read-only: changes would orphan adopted switches')),
		h('section', { key: 'log', class: 'upg-card' }, h('h3', null, 'Log'),
			h('label', null, 'Level', choice({ label: 'Log level', value: 'level' in A.draft ? A.draft.level : s.log_level, disabled: A.busy.level || A.down, closed: A.draw,
				options: [['error', 'Error'], ['warn', 'Warning'], ['info', 'Info'], ['debug', 'Debug']].map(function (x) { return { value: x[0], text: x[1] }; }),
				save: function (x) {
					A.draft.level = x;
					A.act('level', 'set_log_level', { level: x });
				} })),
			h('p', { class: 'upg-weak' }, 'Written to system log. Debug level fills log quickly.')),
		h('section', { key: 'backup', class: 'upg-card' }, h('h3', null, 'Backup'),
			h('p', null, 'Router backups include switch config, snapshots and management keys. Store securely.')),
		h('p', { class: 'upg-weak' }, 'Version ' + s.version + '. An independent project, not affiliated with, endorsed by or supported by Ubiquiti Inc. UniFi is a trademark of Ubiquiti Inc.')
	];
}

function facts(rows) {
	return h('table', { class: 'upg-facts' }, h('tbody', null, rows.map(function (r) {
		return h('tr', { key: r[0] }, h('th', null, r[0]), h('td', null, r[1] || '-'));
	})));
}
