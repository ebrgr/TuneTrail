/* Runs before paint. Only appearance preferences are stored; never a profile. */
(() => {
  const names = ['yuu','varia','midnight','catppuccin','autumn','black','wine','pearl','rosebud','urim','match','lemon',
    // ISSUE-278: terminal-inspired palettes; must mirror themeOrder in themes.go.
    'dracula','nord','nord-light','catppuccin-latte','catppuccin-macchiato','gotham','gotham-day','gruvbox-dark','gruvbox-light','tokyo-night','tokyo-night-day',
    // ISSUE-306: gradient-inspired palettes (light and dark), same order as themeOrder.
    'horizon','horizon-dark','sorbet','sorbet-dark','aurora','aurora-dark','blossom','blossom-dark','opal','opal-dark','synthwave','synthwave-dark','afterglow','afterglow-dark','ember','ember-dark','supernova','supernova-dark','riviera','riviera-dark'];
  const keys = ['bg','bgSecondary','bgTertiary','fg','fgSecondary','fgTertiary','primary','primaryDim','accent','accentDim','error','warning','info','success'];
  const root = document.documentElement;
  const defaultTheme = root.dataset.theme;
  const read = key => { try { return localStorage.getItem(key); } catch { return null; } };
  const write = (key, value) => { try { value === null ? localStorage.removeItem(key) : localStorage.setItem(key, value); return true; } catch { return false; } };
  const cssName = key => '--color-' + key.replace(/[A-Z]/g, c => '-' + c.toLowerCase());
  const valid = palette => palette && typeof palette === 'object' && !Array.isArray(palette) && Object.keys(palette).length === keys.length && keys.every(key => typeof palette[key] === 'string' && /^(#[0-9a-f]{3}|#[0-9a-f]{6}|#[0-9a-f]{8})$/i.test(palette[key]));
  // Classify the actual palette background centrally, including custom palettes and new themes.
  function themeTone(background) {
    let hex = background.replace('#', '');
    if (hex.length === 3) hex = [...hex].map(c => c + c).join('');
    const linear = offset => {
      const value = parseInt(hex.slice(offset, offset + 2), 16) / 255;
      return value <= 0.04045 ? value / 12.92 : ((value + 0.055) / 1.055) ** 2.4;
    };
    const luminance = 0.2126 * linear(0) + 0.7152 * linear(2) + 0.0722 * linear(4);
    return luminance > 0.179 ? 'light' : 'dark';
  }
  let custom = null;
  function apply(name, palette, persist = true) {
    if (name === 'custom' && !valid(palette)) return false;
    if (name !== 'custom' && !names.includes(name)) name = defaultTheme;
    keys.forEach(key => root.style.removeProperty(cssName(key)));
    root.style.removeProperty('background-color');
    root.dataset.theme = name;
    if (name === 'custom') { keys.forEach(key => root.style.setProperty(cssName(key), palette[key])); custom = palette; }
    const background = getComputedStyle(root).getPropertyValue('--color-bg').trim();
    root.dataset.themeTone = themeTone(background);
    if (persist) {
      write('theme', name);
      if (name === 'custom') write('custom-theme', JSON.stringify(palette));
      write('bgcolor', background);
    }
    document.dispatchEvent(new CustomEvent('tunetrail-theme-change')); // ISSUE-111
    return true;
  }
  // Re-read appearance preferences when a suspended document becomes active again.
  function refresh() {
    custom = null;
    try {
      const parsed = JSON.parse(read('custom-theme'));
      if (parsed && typeof parsed === 'object') {
        const {name, ...colors} = parsed;
        if (valid(colors)) custom = colors;
      }
    } catch {}
    const saved = read('theme');
    apply(saved === 'custom' && custom ? 'custom' : names.includes(saved) ? saved : defaultTheme, custom, false);
  }
  refresh();
  window.TuneTrailTheme = {apply, refresh, valid, keys, getCustom: () => custom, reset: () => { apply(defaultTheme, null, false); write('theme', null); write('bgcolor', null); }};
})();
