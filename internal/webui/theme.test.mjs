import assert from 'node:assert/strict';
import {readFileSync} from 'node:fs';
import vm from 'node:vm';
import test from 'node:test';

const script = readFileSync(new URL('../../assets/js/theme.js', import.meta.url), 'utf8');
const palettes = JSON.parse(readFileSync(new URL('../../assets/themes/palettes.json', import.meta.url)));

// Unit harness for the before-paint script; no browser or extra dependency.
function startup(stored = {}, unavailable = false) {
  const values = new Map(Object.entries(stored));
  const vars = new Map();
  const root = {dataset: {theme:'yuu'}, style: {
    setProperty: (key,value) => vars.set(key,value),
    removeProperty: key => vars.delete(key),
  }};
  const context = {
    window: {},
    document: {documentElement:root, dispatchEvent() {}},
    localStorage: {
      getItem(key) {if (unavailable) throw Error('storage disabled'); return values.get(key) ?? null;},
      setItem(key,value) {if (unavailable) throw Error('storage disabled'); values.set(key,value);},
      removeItem(key) {if (unavailable) throw Error('storage disabled'); values.delete(key);},
    },
    CustomEvent: class {},
    getComputedStyle: () => ({getPropertyValue: key => vars.get(key) ?? palettes[root.dataset.theme]?.bg ?? ''}),
  };
  vm.runInNewContext(script, context);
  return {api:context.window.TuneTrailTheme,root,vars,values};
}

test('unavailable storage and invalid saved JSON leave a usable default', () => {
  assert.equal(startup({},true).root.dataset.theme,'yuu');
  assert.equal(startup({theme:'unknown'}).root.dataset.theme,'yuu');
  assert.equal(startup({theme:'custom','custom-theme':'{broken'}).root.dataset.theme,'yuu');
  const blocked = startup({},true);
  assert.equal(blocked.api.apply('black'),true);
  assert.equal(blocked.root.dataset.theme,'black');
});

test('custom colors survive startup and reset clears inline overrides', () => {
  const palette = {...palettes.yuu,primary:'#66bbdd'};
  const current = startup({theme:'custom','custom-theme':JSON.stringify(palette)});
  assert.equal(current.root.dataset.theme,'custom');
  assert.equal(current.vars.get('--color-primary'),'#66bbdd');
  assert.equal(current.api.apply('custom',palette),true);
  assert.equal(current.values.get('theme'),'custom');
  current.api.reset();
  assert.equal(current.root.dataset.theme,'yuu');
  assert.equal(current.vars.size,0);
  assert.equal(current.values.has('theme'),false);
});

test('incomplete and injected palettes cannot set arbitrary CSS', () => {
  const current = startup();
  assert.equal(current.api.apply('custom',{}),false);
  assert.equal(current.api.valid({...palettes.yuu,bg:'red; background:url(https://example.invalid)'}),false);
  assert.equal(current.api.valid({...palettes.yuu,unexpected:'#ffffff'}),false);
  assert.equal(current.root.dataset.theme,'yuu');
  assert.equal(current.vars.size,0);
});

// ISSUE-156: retired layout preferences remain untouched and cannot affect rendering.
test('legacy nav-layout is inert without deleting browser storage', () => {
 const current = startup({'nav-layout':'overlay'});
 assert.equal(current.root.dataset.navLayout,undefined);
 assert.equal(current.values.get('nav-layout'),'overlay');
});

// All bundled palettes derive their tone from bg; names are never classified by a maintained list.
test('palette luminance drives tone on startup, live theme changes and custom colors', () => {
  const current = startup();
  for (const [name, colors] of Object.entries(palettes)) {
    current.api.apply(name);
    const rgb = colors.bg.slice(1).match(/../g).slice(0, 3).map(hex => parseInt(hex, 16) / 255);
    const linear = rgb.map(value => value <= 0.04045 ? value / 12.92 : ((value + 0.055) / 1.055) ** 2.4);
    const luminance = 0.2126 * linear[0] + 0.7152 * linear[1] + 0.0722 * linear[2];
    assert.equal(current.root.dataset.themeTone, luminance > 0.179 ? 'light' : 'dark', name);
  }
  assert.equal(startup({theme:'pearl'}).root.dataset.themeTone,'light');
  current.api.apply('custom', {...palettes.yuu, bg:'#fff'});
  assert.equal(current.root.dataset.themeTone, 'light');
  current.api.apply('custom', {...palettes.yuu, bg:'#000000ff'});
  assert.equal(current.root.dataset.themeTone, 'dark');
});

// ISSUE-354: every bundled theme selects the categorical palette through the existing
// tone classifier, with at least the same perceptual separation as the candidate mockup.
test('software colors stay distinct across all 32 theme tones', () => {
  const css = readFileSync(new URL('../../assets/css/ui/pages/home.css', import.meta.url), 'utf8');
  const blocks = [...css.matchAll(/(?:\[data-theme-tone="light"\] )?\.software-informed \{\s*([^}]*--sw-0[^}]*)\}/g)];
  assert.equal(blocks.length, 2);
  const colors = blocks.map(block => [...block[1].matchAll(/--sw-[\w-]+:(#[0-9a-f]+)/g)].map(match => match[1]));
  const lab = hex => {
    const [r,g,b] = hex.slice(1).match(/../g).map(v => parseInt(v,16)/255).map(v => v <= .04045 ? v/12.92 : ((v+.055)/1.055)**2.4);
    const f = v => v > .008856 ? Math.cbrt(v) : 7.787*v+16/116;
    const x = f((r*.4124+g*.3576+b*.1805)/.95047), y = f(r*.2126+g*.7152+b*.0722), z = f((r*.0193+g*.1192+b*.9505)/1.08883);
    return [116*y-16,500*(x-y),200*(y-z)];
  };
  assert.equal(Object.keys(palettes).length,32);
  for (const theme of Object.keys(palettes)) {
    const tone = startup({theme}).root.dataset.themeTone;
    const selected = colors[tone === 'light' ? 1 : 0].map(lab);
    assert.equal(selected.length,7,theme);
    for (let i=0;i<selected.length;i++) for (let j=i+1;j<selected.length;j++) {
      const distance = Math.hypot(...selected[i].map((v,k) => v-selected[j][k]));
      assert.ok(distance >= 24, `${theme}: colors ${i}/${j}, ΔE76=${distance}`);
    }
  }
});
