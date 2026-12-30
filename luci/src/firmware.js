// Firmware: the versions on the router, in Settings, and installing one.

var NEWEST = 3, PART = 24 * 1024; // a multiple of 3, so that parts of base64 join up

function drawFirmware(A, f) {
	var busy = f.checking || f.models.some(function (m) { return m.releases.some(function (r) { return r.downloading; }); });
	return h('section', { key: 'firmware', class: 'upg-card' },
		h('div', { class: 'upg-title' }, h('h3', null, 'Firmware'), h('span', { class: 'upg-grow' }),
			button(f.checking || A.busy.fwcheck ? 'Checking...' : 'Check for new versions', function () { A.act('fwcheck', 'firmware_check', {}); },
				{ disabled: busy || A.busy.fwcheck || A.down, title: 'Needs internet' })),
		f.failed && h('p', { key: 'failed', class: 'upg-red' }, sentence(f.failed)),
		f.models.map(function (m) { return drawModel(A, m, busy); }),
		h('p', { class: 'upg-weak' }, 'Install from \u22ef menu on switch page. Works offline once on router.'));
}

function drawModel(A, m, busy) {
	var key = 'fw ' + m.model, all = A.list[key], sending = A.busy.upload;
	var show = m.releases.filter(function (r, i) { return all || i < NEWEST || r.kept || r.downloading; });
	return h('div', { key: m.model },
		h('div', { class: 'upg-title upg-model' }, h('h4', null, modelName(m.model)), h('span', { class: 'upg-grow' }), uploadButton(A, m, sending)),
		h('table', { class: 'upg-saved' }, h('tbody', null, show.map(function (r) {
			var mine = 'fw ' + r.version, wait = r.downloading || A.busy[mine];
			return h('tr', { key: r.version },
				h('td', null, r.version, h('div', { class: 'upg-weak' }, 'Released ' + r.released)),
				h('td', null, status(r.kept ? { kind: 'good', text: 'On router' } : wait ? { kind: 'busy', text: 'Downloading...' } : { kind: 'off', text: 'Not on router' })),
				h('td', null, r.kept ? button('Delete...', function () {
					A.set({ dialog: { kind: 'delete_firmware', model: m.model, version: r.version } });
				}, { label: 'Delete firmware ' + r.version, disabled: A.busy[mine] || A.down }) :
					button('Download', function () { A.act(mine, 'firmware_get', { model: m.model, version: r.version }); },
						{ label: 'Download firmware ' + r.version, disabled: busy || wait || A.down, title: 'Needs internet' })));
		}))),
		(all || show.length < m.releases.length) && link(all ? 'Show fewer' : 'Show all ' + m.releases.length, function () {
			A.list[key] = !all;
			A.draw();
		}));
}

// A label acts as the button of the file field inside it.
function uploadButton(A, m, sending) {
	var off = !!(sending || A.down);
	return h('label', { class: 'upg-btn upg-file' + (off ? ' upg-off' : ''), title: 'Firmware file from ui.com' }, sending ? 'Uploading ' + sending : 'Upload file...',
		h('input', { type: 'file', accept: '.bin', disabled: off, 'aria-label': 'Upload firmware for ' + modelName(m.model), onchange: function (ev) {
			var file = ev.target.files[0];
			if (file)
				uploadFirmware(A, m, file);
			ev.target.value = '';
		} }));
}

// Sent in small parts, because what carries them to the router has limits.
function uploadFirmware(A, m, file) {
	var win = A.root.ownerDocument.defaultView, reader = new win.FileReader();
	var end = function (kind, text) {
		delete A.busy.upload;
		A.set({ notice: { kind: kind, text: text } });
		A.refresh();
	};
	A.busy.upload = '0%';
	A.set({ notice: null });
	reader.onerror = function () { end('bad', 'File cannot be read'); };
	reader.onload = function () {
		var bytes = new win.Uint8Array(reader.result);
		var send = function (at) {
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
	var v = A.data.switch, have = v ? v.firmware : [], now = d.now;
	var pick = have.indexOf(d.version) >= 0 ? d.version : have.find(function (x) { return x !== now; }) || have[0];
	if (!pick)
		return {
			title: 'No firmware on router', yes: 'Open Settings', go: function () { A.go('settings'); },
			body: h('p', null, 'Download or upload firmware in Settings first')
		};
	return {
		title: 'Install firmware on switch ' + d.name, yes: 'Install', danger: true,
		body: [facts([['Current', now], ['New', choice({ label: 'Firmware version', value: pick, options: have.map(function (x) {
			return { value: x, text: x + (x === now ? ' (current)' : '') };
		}), save: function (x) { A.set({ dialog: Object.assign({}, d, { version: x }) }); } })]]),
		h('p', null, 'Restarts switch: all ports drop. Do not power off until finished.'),
		h('p', { class: 'upg-weak' }, 'Takes a snapshot first. Config is kept.')],
		go: function () { A.act('upgrade', 'upgrade', { mac: d.mac, version: pick }); }
	};
}
