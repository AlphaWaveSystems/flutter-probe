// A small stand-in for a page's DOM, so the fixed WebView templates can be RUN by a test, not only read. Node runs it:
//
//   node webview_fake_dom.js   (reads {"script" or "scripts": [...], "dom": [...], "location": "...", "title": "..."} from stdin and runs the scripts in order on one page;
//   prints {"result": "<what the last script returned>", "results": [...], "values": {"<id>": "<value of that element at the end>"}})
//
// The same file is used by the Dart test of the agent (probe_agent/test/webview_js_test.dart) and by the Go test of the CLI's lookup function
// (internal/device/webview_template_test.go), which is how both sides of the templates are held to the same behaviour.
//
// It models only what the templates use: elements with a tag, a type, an id, a value, the text a browser shows (innerText, which for an <input> is empty), a
// rectangle, children; document.querySelectorAll for `body *`, `tag`, `#id`, `tag[attr=value]` and `[attr=value]`; focus; a value setter on the input prototypes.
// It is not a browser: a selector it does not know throws, which the template reports as an invalid selector.
'use strict';

const chunks = [];
process.stdin.on('data', (c) => chunks.push(c));
process.stdin.on('end', () => {
  const req = JSON.parse(Buffer.concat(chunks).toString('utf8'));
  process.stdout.write(JSON.stringify(run(req)));
});

function run(req) {
  const all = [];
  const byId = {};
  let active = null;

  class FakeElement {
    constructor(spec) {
      this._spec = spec;
      this.tagName = String(spec.tag || 'div').toUpperCase();
      this.id = spec.id || '';
      this.children = [];
      this.readOnly = spec.readOnly === true;
      this.isContentEditable = spec.editable === true;
      this._text = spec.text || '';
    }
    get innerText() {
      return [this._text].concat(this.children.map((c) => c.innerText)).filter((t) => t !== '').join(' ');
    }
    getBoundingClientRect() {
      const r = this._spec.rect || [10, 10, 100, 20];
      return { left: r[0], top: r[1], width: r[2], height: r[3] };
    }
    scrollIntoView() {}
    focus() { active = this; }
    matches(sel) {
      if (sel === ':disabled') { return this._spec.disabled === true; }
      throw new Error('unsupported selector ' + sel);
    }
    dispatchEvent() { return true; }
    setSelectionRange(a, b) { this.selectionStart = a; this.selectionEnd = b; }
    attr(name) {
      if (name === 'id') { return this.id; }
      const v = this._spec.attrs && this._spec.attrs[name];
      if (v !== undefined) { return v; }
      if (name === 'type' && this.type !== undefined) { return this.type; }
      return undefined;
    }
  }
  class FakeInput extends FakeElement {
    constructor(spec) {
      super(spec);
      this._v = spec.value === undefined ? '' : String(spec.value);
      // as written: a browser reports the type of a known kind in lower case, but the template must not rely on that
      this.type = String(spec.type || 'text');
    }
    get value() { return this._v; }
    set value(x) { this._v = String(x); }
  }
  class FakeTextArea extends FakeElement {
    constructor(spec) {
      super(spec);
      this._v = spec.value === undefined ? '' : String(spec.value);
      this.type = 'textarea';
    }
    get value() { return this._v; }
    set value(x) { this._v = String(x); }
  }

  function build(spec, into) {
    const tag = String(spec.tag || 'div').toLowerCase();
    const e = tag === 'input' ? new FakeInput(spec) : tag === 'textarea' ? new FakeTextArea(spec) : new FakeElement(spec);
    all.push(e);
    if (e.id) { byId[e.id] = e; }
    into.push(e);
    (spec.children || []).forEach((c) => { e.children.push(build(c, [])); });
    return e;
  }
  const top = [];
  (req.dom || []).forEach((s) => build(s, top));

  function matcher(sel) {
    let m = /^#([A-Za-z0-9_-]+)$/.exec(sel);
    if (m) { return (e) => e.id === m[1]; }
    m = /^([a-z]*)\[([a-z-]+)=["']?([^"'\]]*)["']?\]$/.exec(sel);
    if (m) { return (e) => (m[1] === '' || e.tagName.toLowerCase() === m[1]) && e.attr(m[2]) === m[3]; }
    m = /^([a-z]+)$/.exec(sel);
    if (m) { return (e) => e.tagName.toLowerCase() === m[1]; }
    throw new Error('unsupported selector ' + sel);
  }
  const document = {
    querySelectorAll(sel) { return sel === 'body *' ? all.slice() : all.filter(matcher(sel)); },
    get activeElement() { return active; },
    title: req.title || '',
  };
  const location = { href: req.location || 'about:blank' };
  const window = {
    getComputedStyle() { return { visibility: 'visible', display: 'block' }; },
    innerWidth: 400, innerHeight: 800,
    HTMLInputElement: FakeInput, HTMLTextAreaElement: FakeTextArea,
  };
  class InputEvent { constructor(type, init) { this.type = type; Object.assign(this, init); } }
  class MouseEvent { constructor(type, init) { this.type = type; Object.assign(this, init); } }

  // The scripts are the templates of this repository, run on purpose; nothing else reaches this function.
  const results = (req.scripts || [req.script]).map((script) =>
    new Function('document', 'window', 'location', 'InputEvent', 'MouseEvent', 'return ' + script)(document, window, location, InputEvent, MouseEvent));
  const values = {};
  all.forEach((e) => { if (e.id && e.value !== undefined) { values[e.id] = e.value; } });
  return { result: results[results.length - 1], results: results, values: values };
}
