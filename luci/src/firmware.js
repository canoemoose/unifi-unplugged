// Firmware: the versions on the router, in Settings, and installing one.

var PART = 24 * 1024; // a multiple of 3, so that parts of base64 join up

// isFetching is while the router is getting something from the internet.
function isFetching(f) {
	return f.checking || f.models.some(function (m) { return m.releases.some(function (r) { return r.downloading; }); });
}

// The card is about files. Installing them is in the Switches card, and on the
// page of a switch.
function drawFirmware(A, f) {
	var busy = isFetching(f), one = f.models.length === 1;
	return h('section', { key: 'firmware', class: 'upg-card upg-even' },
		h('div', { class: 'upg-title' }, h('h3', null, 'Cached firmware'), h('span', { class: 'upg-grow' }),
			h('div', { class: 'upg-buttons' }, one && uploadButton(A, f.models[0], A.busy.upload),
				button(h('i', { class: 'upg-reload' + (f.checking || A.busy.fwcheck ? ' upg-turning' : '') }), function () { A.act('fwcheck', 'firmware_check', {}); },
					{ kind: 'icon', label: f.checking || A.busy.fwcheck ? 'Checking...' : 'Check for new versions', disabled: busy || A.busy.fwcheck || A.down, title: 'Check for new versions (needs internet)' }))),
		A.fwNote && h('div', { key: 'news' }, closable(A.fwNote, function () { A.set({ fwNote: null }); })),
		f.models.map(function (m) { return drawModel(A, m, busy, one); }));
}

// Those on the router and the newest one are listed. The rest are old.
function drawModel(A, m, busy, one) {
	var key = 'fw ' + m.model, all = A.list[key];
	var show = m.releases.filter(function (r, i) { return all || !i || r.kept || r.downloading; });
	return h('div', { key: m.model },
		!one && h('div', { class: 'upg-title upg-model' }, h('h4', null, modelName(m.model)), h('span', { class: 'upg-grow' }), uploadButton(A, m, A.busy.upload)),
		h('table', { class: 'upg-saved' }, h('tbody', null, show.map(function (r) {
			var mine = 'fw ' + r.version, wait = r.downloading || A.busy[mine] && !r.kept;
			return h('tr', { key: r.version },
				h('td', null, r.version, h('div', { class: 'upg-weak' }, [one && modelName(m.model), r.released && 'released ' + r.released, r.untested && 'not tested'].filter(Boolean).join(' \u00b7 '))),
				h('td', null, r.kept ? status({ kind: 'good', text: 'On router' }) : wait && status({ kind: 'busy', text: 'Downloading...' })),
				h('td', null, r.kept ? button(h('i', { class: 'upg-bin' }), function () {
					A.set({ dialog: { kind: 'delete_firmware', model: m.model, version: r.version } });
				}, { kind: 'icon', label: 'Delete firmware ' + r.version, title: 'Delete', disabled: A.busy[mine] || A.down }) :
					button('Download', function () { A.act(mine, 'firmware_get', { model: m.model, version: r.version }); },
						{ kind: 'get', label: 'Download firmware ' + r.version, disabled: busy || wait || A.down, title: 'Needs internet' })));
		}))),
		(all || show.length < m.releases.length) && h('p', { class: 'upg-older' }, link(all ? 'Hide older versions' : 'Show older versions', function () {
			A.list[key] = !all;
			A.draw();
		})));
}

// A label acts as the button of the file field inside it.
function uploadButton(A, m, sending) {
	var off = !!(sending || A.down);
	return h('label', { class: 'upg-btn upg-file' + (off ? ' upg-off' : ''), title: 'Firmware file from ui.com' }, sending ? 'Upload ' + sending : 'Upload file...',
		h('input', { type: 'file', accept: '.bin', disabled: off, 'aria-label': 'Upload firmware for ' + modelName(m.model), onchange: function (ev) {
			var file = ev.target.files[0];
			if (file)
				uploadFirmware(A, m, file);
			ev.target.value = '';
		} }));
}

// drawUpdate is for the newest version there is, from the Switches card.
function drawUpdate(A, d) {
	var s = d.sw;
	if (!s.update_ready)
		return getFirst(A, [s]);
	return {
		title: 'Update firmware on switch ' + s.name + '?', yes: 'Update', danger: true,
		body: [facts([['Current', s.firmware], ['New', s.update]]), s.update_untested && untested([s.update]), h('p', null, DROPS), h('p', { class: 'upg-weak' }, 'Takes a snapshot first. Config is kept.')],
		go: function () { A.act('update ' + s.mac, 'upgrade', { mac: s.mac, version: s.update }); }
	};
}

function drawUpdateAll(A, d) {
	var due = savedList(A, d).filter(function (s) { return s.update; }), on = due.filter(function (s) { return s.state === 'online'; });
	var now = on.filter(function (s) { return s.update_ready; });
	var names = function (list) { return list.map(function (s) { return s.name; }).join(', '); };
	var off = due.filter(function (s) { return s.state !== 'online'; }), missing = on.filter(function (s) { return !s.update_ready; });
	if (!now.length)
		return getFirst(A, missing.length ? missing : d.list.filter(function (s) { return s.update; }));
	return {
		title: 'Update firmware on all switches?', yes: 'Update all', danger: true,
		body: [h('p', null, 'Updates ' + plural(now.length, 'switch', 'switches') + ', one at a time, furthest from router first. Stops if one fails.'),
			untested(now.filter(function (s) { return s.update_untested; }).map(function (s) { return s.update; })),
			h('p', null, DROPS + ' Allow 2 min per switch.'),
			missing.length > 0 && h('p', null, 'Firmware not on router, skipped: ' + names(missing)),
			off.length > 0 && h('p', null, 'Offline, skipped: ' + names(off))],
		go: function () { A.act('upgrade_all', 'upgrade_all', {}); }
	};
}

// A caveat, not a block: the version may well work.
function untested(versions) {
	var list = versions.filter(function (v, i) { return versions.indexOf(v) === i; });
	return list.length > 0 && h('p', null, 'Firmware ' + list.join(', ') + ' not tested with this controller. Try on one switch first.');
}

var DROPS = 'Restart drops all ports. Do not power off meanwhile.';

// A newer version is known, but its file has to be fetched first.
function getFirst(A, list) {
	var version = list[0].update, model = list[0].model;
	return {
		title: 'Firmware ' + version + ' not on router', yes: 'Download',
		body: h('p', null, 'Download first (needs internet), or upload file in Cached firmware. Then update.'),
		go: function () { A.act('fw ' + version, 'firmware_get', { model: model, version: version }); }
	};
}

// Sent in small parts, because what carries them to the router has limits.
function uploadFirmware(A, m, file) {
	var win = A.root.ownerDocument.defaultView, reader = new win.FileReader();
	var end = function (kind, text) {
		delete A.busy.upload;
		A.set(A.page.name === 'settings' ? { fwNote: { kind: kind, text: text } } : { notice: { kind: kind, text: text } });
		A.refresh();
	};
	A.busy.upload = '0%';
	A.set({ fwNote: null });
	reader.onerror = function () { end('bad', 'File cannot be read'); };
	reader.onload = function () {
		var bytes = new win.Uint8Array(reader.result);
		var send = function (at) {
			if (!A.root.isConnected)
				return; // the page was left
			var to = Math.min(at + PART, bytes.length), last = to === bytes.length;
			return A.ask('firmware_upload', { model: m.model, offset: at, data: base64url(win, bytes.subarray(at, to)), last: last }).then(function (r) {
				if (r.error)
					return end('bad', sentence(r.error));
				if (last)
					return end('good', '\u2713 Firmware ' + r.version + ' on router');
				A.busy.upload = Math.round(100 * to / bytes.length) + '%';
				A.draw();
				return send(to);
			});
		};
		send(0);
	};
	// The rest of a bigger file is not for this chip.
	reader.readAsArrayBuffer(file.slice(0, m.upload_size));
}

// The form for URLs, because GL's web server refuses the signs + and =.
function base64url(win, bytes) {
	var s = '';
	bytes.forEach(function (b) { s += String.fromCharCode(b); });
	return win.btoa(s).replace(/\+/g, '-').replace(/\//g, '_').replace(/=/g, '');
}

function drawInstall(A, d) {
	var v = A.data.switch, have = v ? v.firmware : [], old = v && v.untested || [], now = d.now;
	var pick = have.indexOf(d.version) >= 0 ? d.version : have.find(function (x) { return x !== now; }) || have[0];
	if (!pick)
		return {
			title: 'No firmware on router', yes: 'Open Settings', go: function () { A.go('settings'); },
			body: h('p', null, 'Download or upload firmware in Settings first')
		};
	return {
		title: 'Install firmware on switch ' + d.name, yes: 'Install', danger: true,
		body: [facts([['Current', now], ['New', choice({ label: 'Firmware version', value: pick, options: have.map(function (x) {
			return { value: x, text: x + (x === now ? ' (current)' : '') + (old.indexOf(x) >= 0 ? ' (not tested)' : '') };
		}), save: function (x) { A.set({ dialog: Object.assign({}, d, { version: x }) }); } })]]),
		old.indexOf(pick) >= 0 && untested([pick]),
		h('p', null, 'Restarts switch: all ports drop. Do not power off until finished.'),
		h('p', { class: 'upg-weak' }, 'Takes a snapshot first. Config is kept.')],
		go: function () { A.act('upgrade', 'upgrade', { mac: d.mac, version: pick }); }
	};
}
