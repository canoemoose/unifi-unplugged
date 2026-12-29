// A very small way to draw: the views return a description of the page, and
// patch() changes only what is different. So a refresh never replaces a field
// someone is typing in, or a menu that is open.
//
// Text is only ever added as text. There is no way to add HTML.

// h describes an element. attrs can hold key (which one it is, in a list),
// onclick and the like, and onmount, which runs once when it is on the page.
function h(tag, attrs) {
	return { tag: tag, attrs: attrs || {}, kids: Array.prototype.slice.call(arguments, 2) };
}

// flatten gives each child a key: its own, or its place. A child that is left
// out (null, false) still counts as a place, so the others keep theirs.
function flatten(kids, prefix, out) {
	kids.forEach(function (k, i) {
		if (k === null || k === undefined || k === false || k === true || k === '')
			return;
		if (Array.isArray(k)) {
			flatten(k, prefix + i + '/', out);
			return;
		}
		var v = typeof k === 'object' ? k : { text: String(k) };
		out.push({ v: v, key: prefix + (v.attrs && v.attrs.key !== undefined ? 'k' + v.attrs.key : i) });
	});
	return out;
}

function patch(el, kids) {
	var later = [];
	patchKids(el, kids, later);
	later.forEach(function (f) { f(); });
}

function patchKids(el, kids, later) {
	var want = flatten(kids, '', []), old = {};
	Array.from(el.childNodes).forEach(function (n) {
		if (n._key !== undefined)
			old[n._key] = n;
	});
	var nodes = want.map(function (w) {
		var n = old[w.key], tag = w.v.tag;
		if (n && (n._tag || '') === (tag || ''))
			delete old[w.key];
		else {
			n = tag ? el.ownerDocument.createElement(tag) : el.ownerDocument.createTextNode('');
			n._key = w.key;
			n._tag = tag;
			if (tag && w.v.attrs.onmount)
				later.push(function () { w.v.attrs.onmount(n); });
		}
		return n;
	});
	// The old ones go first, so that nothing that stays has to move: a field
	// that is moved loses its focus.
	Object.keys(old).forEach(function (k) { old[k].remove(); });
	var at = el.firstChild;
	nodes.forEach(function (n, i) {
		if (n === at)
			at = at.nextSibling;
		else
			el.insertBefore(n, at);
		if (n._tag)
			patchElement(n, want[i].v, later);
		else if (n.data !== want[i].v.text)
			n.data = want[i].v.text;
	});
}

function patchElement(el, v, later) {
	// Changing the choices of a menu that is open would close it.
	if (el._open)
		return;
	var was = el._attrs || {}, now = v.attrs;
	Object.keys(was).forEach(function (k) {
		if (!(k in now))
			setAttr(el, k, null);
	});
	patchKids(el, v.kids, later);
	Object.keys(now).forEach(function (k) {
		setAttr(el, k, now[k]);
	});
	el._attrs = now;
}

function setAttr(el, k, x) {
	if (k === 'key' || k === 'onmount')
		return;
	if (k.slice(0, 2) === 'on') {
		el._on = el._on || {};
		if (!(k in el._on))
			el.addEventListener(k.slice(2), function (ev) {
				if (el._on[k])
					el._on[k](ev);
			});
		el._on[k] = x;
		return;
	}
	if (k === 'value') {
		// The text someone is typing is theirs until they leave the field.
		if (el === el.ownerDocument.activeElement && el._tag === 'input')
			return;
		x = x === null || x === undefined ? '' : String(x);
		if (el.value !== x)
			el.value = x;
		return;
	}
	if (k === 'checked') {
		if (el.checked !== !!x)
			el.checked = !!x;
		return;
	}
	if (x === null || x === undefined || x === false)
		el.removeAttribute(k);
	else {
		x = x === true ? '' : String(x);
		if (el.getAttribute(k) !== x)
			el.setAttribute(k, x);
	}
}

// ---- parts used all over ----

function button(text, onclick, o) {
	o = o || {};
	return h('button', {
		type: 'button', class: 'upg-btn' + (o.kind ? ' upg-' + o.kind : ''), disabled: !!o.disabled,
		title: o.title, 'aria-expanded': o.expanded, 'aria-label': o.label, 'aria-pressed': o.pressed, onclick: onclick
	}, text);
}

// textField saves on Enter or when it is left, and puts the old text back on
// Escape.
function textField(o) {
	return h('input', {
		type: 'text', class: 'upg-in ' + (o.class || ''), value: o.value, maxlength: o.max || 32, placeholder: o.placeholder,
		'aria-label': o.label, disabled: !!o.disabled, inputmode: o.inputmode, autocomplete: 'off', spellcheck: 'false',
		onfocus: function (ev) { ev.target._was = ev.target.value; },
		onkeydown: function (ev) {
			if (ev.key === 'Escape') {
				ev.target.value = ev.target._was;
				ev.target.blur();
			} else if (ev.key === 'Enter' && !ev.isComposing)
				ev.target.blur();
		},
		onblur: function (ev) {
			var text = ev.target.value.trim(), was = ev.target._was;
			if (was === undefined || text === was)
				o.cancel();
			else
				o.save(text);
		}
	});
}

function choice(o) {
	var open = function (ev) { ev.target._open = true; }, closed = function (ev) { ev.target._open = false; };
	return h('select', {
		class: 'upg-in', value: o.value, disabled: !!o.disabled, 'aria-label': o.label,
		onmousedown: open,
		onkeydown: function (ev) {
			if (ev.key === ' ' || ev.key === 'Enter' || ev.altKey)
				open(ev);
			else if (ev.key === 'Escape' || ev.key === 'Tab')
				closed(ev);
		},
		onblur: function (ev) {
			closed(ev);
			if (o.closed)
				o.closed();
		},
		onchange: function (ev) {
			closed(ev);
			o.save(ev.target.value);
		}
	}, o.options.map(function (x) {
		return h('option', { key: x.value, value: x.value, disabled: !!x.disabled }, x.text);
	}));
}

function checkbox(text, note, on, o) {
	return h('label', { class: 'upg-check' },
		h('input', { type: 'checkbox', checked: on, disabled: !!o.disabled, onchange: function (ev) { o.save(ev.target.checked); } }),
		h('span', null, text, note && h('small', null, note)));
}

function note(kind, kids, buttons) {
	return h('div', { class: 'upg-note upg-' + kind, role: kind === 'bad' ? 'alert' : 'status' },
		h('div', { class: 'upg-grow' }, kids), buttons && h('div', { class: 'upg-buttons' }, buttons));
}

function swatch(colour) {
	return h('i', { class: 'upg-swatch', style: 'background:' + colour });
}

function status(p) {
	return h('span', { class: 'upg-pill upg-' + p.kind }, h('i', { class: 'upg-dot' }), p.text);
}
