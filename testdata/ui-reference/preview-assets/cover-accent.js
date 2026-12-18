/* ISSUE-391: the "Now playing" block takes its colour from the album cover in every theme.
   The server sends the cover's three colours; this adjusts them to the active theme's
   tokens. It is a port of internal/coveraccent (For and Mix) and must stay equal to it. */
(() => {
  const TEXT = 4.5, FILL = 3.1, TINT = 0.14;
  const toLinear = c => c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4;
  const fromLinear = c => c <= 0.0031308 ? 12.92 * c : 1.055 * c ** (1 / 2.4) - 0.055;

  // #rgb, #rrggbb or #rrggbbaa (custom themes allow all three; alpha is ignored).
  function parse(value) {
    let hex = String(value).trim();
    if (!/^#([0-9a-f]{3}|[0-9a-f]{6}|[0-9a-f]{8})$/i.test(hex)) return null;
    if (hex.length === 4) hex = '#' + [...hex.slice(1)].map(c => c + c).join('');
    return [1, 3, 5].map(i => toLinear(parseInt(hex.slice(i, i + 2), 16) / 255));
  }
  function oklab([r, g, b]) {
    const l = Math.cbrt(0.4122214708 * r + 0.5363325363 * g + 0.0514459929 * b);
    const m = Math.cbrt(0.2119034982 * r + 0.6806995451 * g + 0.1073969566 * b);
    const s = Math.cbrt(0.0883024619 * r + 0.2817188376 * g + 0.6299787005 * b);
    return [0.2104542553 * l + 0.793617785 * m - 0.0040720468 * s,
      1.9779984951 * l - 2.428592205 * m + 0.4505937099 * s,
      0.0259040371 * l + 0.7827717662 * m - 0.808675766 * s];
  }
  function fromOklab(L, a, b) {
    const l = (L + 0.3963377774 * a + 0.2158037573 * b) ** 3;
    const m = (L - 0.1055613458 * a - 0.0638541728 * b) ** 3;
    const s = (L - 0.0894841775 * a - 1.291485548 * b) ** 3;
    return [4.0767416621 * l - 3.3077115913 * m + 0.2309699292 * s,
      -1.2684380046 * l + 2.6097574011 * m - 0.3413193965 * s,
      -0.0041960863 * l - 0.7034186147 * m + 1.707614701 * s];
  }
  const toHex = linear => '#' + linear.map(v =>
    Math.round(fromLinear(Math.min(1, Math.max(0, v))) * 255).toString(16).padStart(2, '0')).join('');
  // Gamut mapping: lower the chroma until the colour fits sRGB.
  function lchHex(L, C, H) {
    for (;;) {
      const linear = fromOklab(L, C * Math.cos(H * Math.PI / 180), C * Math.sin(H * Math.PI / 180));
      if (linear.every(v => v >= -0.0005 && v <= 1.0005) || C <= 0) return toHex(linear);
      C = Math.max(0, C - 0.004);
    }
  }
  const luminance = ([r, g, b]) => 0.2126 * r + 0.7152 * g + 0.0722 * b;
  function contrast(a, b) {
    const x = parse(a), y = parse(b);
    if (!x || !y) return 1;
    const [lo, hi] = [luminance(x), luminance(y)].sort((p, q) => p - q);
    return (hi + 0.05) / (lo + 0.05);
  }
  // CSS color-mix(in oklab, a p, b).
  function mix(a, b, p) {
    const x = oklab(parse(a) ?? [0, 0, 0]), y = oklab(parse(b) ?? [0, 0, 0]);
    return toHex(fromOklab(...x.map((v, i) => v * p + y[i] * (1 - p))));
  }
  // Move only the lightness away from the surface until the contrast reaches target.
  function solve([L, C, H], surface, target, dark) {
    for (let i = 0; i < 80 && L >= 0.15 && L <= 0.98; i++, L += dark ? 0.01 : -0.01) {
      const hex = lchHex(L, C, H);
      if (contrast(hex, surface) >= target) return hex;
    }
    return null;
  }

  // null means this theme keeps its own colours.
  function colors(palette, theme) {
    const bg = parse(theme.bg), fg = parse(theme.fg);
    if (!bg || !fg || !parse(theme.bgSecondary)) return null;
    const dark = luminance(bg) < luminance(fg);
    const fills = palette.map(colour => solve(colour, theme.bg, FILL, dark));
    if (fills.length !== 3 || fills.includes(null)) return null;
    let tint = theme.bgSecondary;
    for (const share of [TINT, TINT * 0.7]) {
      const candidate = mix(fills[0], theme.bgSecondary, share);
      if (contrast(theme.fg, candidate) >= TEXT && contrast(theme.fgSecondary, candidate) >= TEXT) {
        tint = candidate;
        break;
      }
    }
    const text = solve(palette[0], tint, TEXT, dark);
    if (!text || !solve(palette[0], theme.bg, TEXT, dark)) return null;
    return {fill: fills[0], 'fill-2': fills[1], text, tint, border: mix(fills[0], theme.bgTertiary, 0.38)};
  }

  // "L C H,L C H,L C H" as written by the server.
  function palette(value) {
    const list = String(value).split(',').map(part => part.trim().split(/\s+/).map(Number));
    return list.length === 3 && list.every(c => c.length === 3 && c.every(Number.isFinite)) ? list : null;
  }

  function paint(element) {
    const cover = palette(element.dataset.accentColors);
    const style = getComputedStyle(document.documentElement);
    const token = name => style.getPropertyValue('--color-' + name).trim();
    const result = cover && colors(cover, {bg: token('bg'), bgSecondary: token('bg-secondary'),
      bgTertiary: token('bg-tertiary'), fg: token('fg'), fgSecondary: token('fg-secondary')});
    if (!result) {
      element.removeAttribute('data-accent');
      element.removeAttribute('style');
      return;
    }
    for (const [name, value] of Object.entries(result)) element.style.setProperty('--cap-' + name, value);
    element.setAttribute('data-accent', '');
  }
  const paintAll = () => document.querySelectorAll('[data-now-playing][data-accent-colors]').forEach(paint);

  window.TuneTrailAccent = {colors, palette, paint};
  document.addEventListener('tunetrail-theme-change', paintAll);
  paintAll();
})();
