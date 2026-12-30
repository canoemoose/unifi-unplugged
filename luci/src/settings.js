// The Settings page.

function drawSettings(A) {
	var s = A.data.settings, clock = A.clock(), place = vlanPlace(A.host.kind, s.gl), line = layoutNote(s.gl, s.vlans.layout);
	return [
		crumbs(A, 'Settings'),
		h('header', null, h('h2', null, 'Settings')),
		h('section', { key: 'vlans', class: 'upg-card' },
			h('div', { class: 'upg-title' }, h('h3', null, 'Router VLANs'), h('span', { class: 'upg-grow' }), place.link && vlanLink(A)),
			drawProblems(A, s.vlans, s.gl, true),
			line && h('p', { class: 'upg-weak' }, line),
			s.vlans.networks.length > 0 && h('table', null,
				h('thead', null, h('tr', null, ['VLAN', 'Name', 'Subnet', 'Uplink port'].map(function (t) { return h('th', { key: t }, t); }))),
				h('tbody', null, s.vlans.networks.map(function (n) {
					return h('tr', { key: n.vlan }, h('td', null, swatch(vlanColour(n.vlan, untaggedVLAN(s.vlans.networks))), n.vlan), h('td', null, n.name || '-'),
						h('td', null, n.subnet || '-'), h('td', null, n.tagged ? 'Tagged' : 'Untagged'));
				}))),
			noOtherVLANs(s.vlans) && h('p', { key: 'none', class: 'upg-weak' }, 'No other VLANs on router, all switch ports on same network'),
			!place.link && h('p', { key: 'place', class: 'upg-weak' }, 'Configured in ' + place.text)),
		h('section', { key: 'clock', class: 'upg-card' },
			h('div', { class: 'upg-title' }, h('h3', null, 'Router clock'), h('span', { class: 'upg-grow' }), clock.state !== 'ntp' && setClockButton(A)),
			facts([['Time', when(clock.time)], ['Source', clockText(clock.state)]]),
			clock.state !== 'ntp' && !clock.rtc && h('p', { key: 'rtc', class: 'upg-weak' }, 'Lost on power-off (no RTC)')),
		h('section', { key: 'controller', class: 'upg-card' }, h('h3', null, 'Controller'),
			facts([['Inform URL', s.inform_url], ['Listens on', s.listen],
				['Log level', h('span', { class: 'upg-with-link' }, choice({ label: 'Log level', value: 'level' in A.draft ? A.draft.level : s.log_level, disabled: A.busy.level || A.down, closed: A.draw,
					options: [['error', 'Error'], ['warn', 'Warning'], ['info', 'Info'], ['debug', 'Debug (fills log quickly)']].map(function (x) { return { value: x[0], text: x[1] }; }),
					save: function (x) {
						A.draft.level = x;
						A.act('level', 'set_log_level', { level: x });
					} }), h('a', { class: 'upg-link', href: A.host.logLink }, 'View log'))],
				['Version', s.version]])),
		h('p', { class: 'upg-weak' }, 'An independent project, not affiliated with, endorsed by or supported by Ubiquiti Inc. UniFi is a trademark of Ubiquiti Inc.')
	];
}

function facts(rows) {
	return h('table', { class: 'upg-facts' }, h('tbody', null, rows.map(function (r) {
		return h('tr', { key: r[0] }, h('th', null, r[0]), h('td', null, r[1] || '-'));
	})));
}
