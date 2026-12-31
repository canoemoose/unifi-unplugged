// The Settings page.

function drawSettings(A) {
	var s = A.data.settings, clock = A.clock(), place = vlanPlace(A.host.kind, s.gl), line = layoutNote(s.gl, s.vlans.layout);
	return [
		top(A, 'Settings'),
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
		drawSaved(A, s.saved),
		drawFirmware(A, A.data.firmware),
		h('p', { class: 'upg-weak' }, 'An independent project, not affiliated with, endorsed by or supported by Ubiquiti Inc. UniFi is a trademark of Ubiquiti Inc.')
	];
}

function facts(rows) {
	return h('table', { class: 'upg-facts' }, h('tbody', null, rows.map(function (r) {
		return h('tr', { key: r[0] }, h('th', null, r[0]), h('td', null, r[1] || '-'));
	})));
}

// Every switch that the router has something of, there or not.
function drawSaved(A, v) {
	var updating = v.list.some(isUpdating) || A.busy.upgrade_all;
	var running = v.list.some(function (s) { return s.result === 'waiting'; }) || updating || A.busy.reset_all || A.busy.forget_all;
	var due = v.list.some(function (s) { return s.update && s.state === 'online'; });
	var all = function (text, kind, states) {
		var some = v.list.some(function (s) { return states.indexOf(s.state) >= 0; });
		return button(text, function () { A.set({ menu: '', dialog: { kind: kind, list: v.list } }); }, { kind: 'item upg-wipe', disabled: !some || running || A.down });
	};
	return h('section', { key: 'saved', class: 'upg-card upg-even' },
		h('div', { class: 'upg-title' }, h('h3', null, 'Switches'), h('span', { class: 'upg-grow' }),
			h('div', { class: 'upg-buttons' },
				(due || updating) && button(updating ? 'Updating...' : 'Update all...', function () { A.set({ dialog: { kind: 'update_all', list: v.list } }); },
					{ kind: 'primary', disabled: running || A.down }),
				v.list.length > 0 && menu(A, 'all', 'More for all switches', [
					all('Reset all...', 'reset_all', ['online']), all('Forget all...', 'forget_all', ['online', 'saved'])], '', 'upg-list'))),
		!v.list.length && h('p', { class: 'upg-weak' }, 'No saved switches'),
		v.list.length > 0 && h('table', { class: 'upg-saved' }, h('tbody', null, v.list.map(function (s) {
			var off = running || s.state === 'resetting' || A.busy['forget ' + s.mac] || A.down;
			return h('tr', { key: s.mac }, h('td', null, s.name, h('div', { class: 'upg-weak' }, s.mac + (s.firmware ? ' \u00b7 firmware ' + s.firmware : '')),
				s.updating === 'failed' && h('div', { class: 'upg-red' }, sentence(s.update_error))),
				h('td', null, status(savedPill(s, v.forgetting, A.down))),
				h('td', null, h('div', { class: 'upg-buttons' }, s.update && s.state === 'online' && !isUpdating(s) && button('Update...', function () {
					A.set({ dialog: { kind: 'update', sw: s } });
				}, { label: 'Update switch ' + s.name, title: 'Firmware ' + s.update + ' available', disabled: running || A.busy['update ' + s.mac] || A.down }),
					s.state !== 'none' && menu(A, 'saved ' + s.mac, 'More for switch ' + s.name, [
						button('Factory reset...', function () {
							A.set({ menu: '', dialog: { kind: 'reset', mac: s.mac, name: s.name, stay: true } });
						}, { kind: 'item upg-wipe', label: 'Factory reset switch ' + s.name, disabled: off || s.state !== 'online' }),
						button('Forget...', function () {
							A.set({ menu: '', dialog: { kind: 'forget', mac: s.mac, name: s.name, offline: s.state === 'offline', waiting: s.state === 'saved', stay: true } });
						}, { kind: 'item upg-wipe', label: 'Forget switch ' + s.name, disabled: off })], '', 'upg-list'))));
		}))));
}

function isUpdating(s) {
	return s.updating === 'queued' || s.updating === 'updating';
}

function savedPill(s, forgetting, down) {
	if (down)
		return { kind: 'off', text: 'Unknown' };
	if (s.result === 'waiting' || s.state === 'resetting')
		return { kind: 'busy', text: 'Resetting...' };
	if (isUpdating(s))
		return { kind: s.updating === 'queued' ? 'off' : 'busy', text: s.updating === 'queued' ? 'Update queued' : 'Updating...' };
	if (s.updating === 'failed' && s.state === 'online')
		return { kind: 'bad', text: 'Update failed' };
	if (s.result === 'failed')
		return { kind: 'bad', text: 'Reset not confirmed' };
	return {
		online: { kind: 'good', text: 'Online' },
		offline: { kind: 'off', text: s.result === 'skipped' ? 'Offline, skipped' : 'Offline' },
		saved: { kind: 'off', text: 'Config saved' },
		none: { kind: 'off', text: forgetting ? 'Forgotten' : 'Factory default' }
	}[s.state];
}
