// Renders ../art into every icon the apps use: the phone app's tiles, icons and splash screen, the
// catalog icon, the Windows app's icon.ico and the Mac app's icon.icns (needs Playwright's
// Chromium): node render-art.js
const { chromium } = require('playwright');
const fs = require('fs');
const path = require('path');

const root = path.join(__dirname, '..');
const assets = path.join(root, 'app-uwp', 'RawPhotos', 'Assets');
const uri = name => 'data:image/svg+xml;base64,' + fs.readFileSync(path.join(root, 'art', name)).toString('base64');
const PLATE = '#481414';

const box = (left, top, width, height, more) =>
  `position:absolute;left:${left}px;top:${top}px;width:${width}px;height:${height}px;${more || ''}`;
const img = (name, left, top, width, height) => `<img src="${uri(name)}" style="${box(left, top, width, height)}">`;

// the icon with its background, from the drawing made for that size
function plated(side) {
  if (side === 16) return img('icon-16.svg', 0, 0, 16, 16);
  if (side === 20) return img('icon-24.svg', -2, -2, 24, 24);
  if (side === 24) return img('icon-24.svg', 0, 0, 24, 24);
  // a unit of side / 32 keeps the edges on whole pixels, or close to it
  if (side <= 64) return `<div style="${box(0, 0, side, side, `background:${PLATE}`)}"></div>` + bare(side, side, side / 32);
  return img('icon.svg', 0, 0, side, side);
}

// the picture alone with film holes `unit` px wide, its monitor in the middle; the tile gives the background
function bare(w, h, unit) {
  return img('picture.svg', Math.round((w - 24 * unit) / 2), Math.round((h - 24 * unit) / 2), 25 * unit, 24 * unit);
}

// macOS wants a rounded shape that fills 824 of 1024
function mac(side) {
  const k = side / 1024, plate = Math.round(824 * k / 2) * 2, at = (side - plate) / 2, unit = 24 * k;
  return `<div style="${box(at, at, plate, plate, `background:${PLATE};border-radius:${185 * k}px`)}"></div>` +
    img('picture.svg', (side - 24 * unit) / 2, (side - 24 * unit) / 2, 25 * unit, 24 * unit);
}

function ico(images) {   // [side, png]
  const head = Buffer.alloc(6 + 16 * images.length);
  head.writeUInt16LE(1, 2);
  head.writeUInt16LE(images.length, 4);
  let at = head.length;
  images.forEach(([side, png], i) => {
    const e = 6 + 16 * i;
    head[e] = head[e + 1] = side % 256;   // 0 means 256
    head.writeUInt16LE(1, e + 4);
    head.writeUInt16LE(32, e + 6);
    head.writeUInt32LE(png.length, e + 8);
    head.writeUInt32LE(at, e + 12);
    at += png.length;
  });
  return Buffer.concat([head, ...images.map(x => x[1])]);
}

function icns(images) {   // [type, png]
  const part = (type, data) => {
    const head = Buffer.alloc(8);
    head.write(type, 0, 'latin1');
    head.writeUInt32BE(data.length + 8, 4);
    return Buffer.concat([head, data]);
  };
  return part('icns', Buffer.concat(images.map(([type, png]) => part(type, png))));
}

(async () => {
  const browser = await chromium.launch();
  const page = await browser.newPage({ deviceScaleFactor: 1 });
  const draw = async (w, h, html) => {
    await page.setViewportSize({ width: w, height: h });
    await page.setContent(`<html><body style="margin:0;overflow:hidden;background:transparent">${html}</body></html>`);
    await page.waitForFunction(() => [...document.images].every(i => i.complete && i.naturalWidth));
    return page.screenshot({ omitBackground: true });
  };
  const save = (dir, name, data) => fs.writeFileSync(path.join(dir, name), data);

  for (const [s, k] of [[100, 1], [200, 2], [400, 4]]) {
    const tile = async (name, w, h, unit) => save(assets, `${name}.scale-${s}.png`, await draw(w * k, h * k, bare(w * k, h * k, unit * k)));
    await tile('Square150x150Logo', 150, 150, 3);
    await tile('Square71x71Logo', 71, 71, 2);
    await tile('Square44x44Logo', 44, 44, 1.25);
    await tile('SplashScreen', 620, 300, 6);
    save(assets, `StoreLogo.scale-${s}.png`, await draw(50 * k, 50 * k, img('icon.svg', 0, 0, 50 * k, 50 * k)));
  }
  // the app list and taskbar icon at exact sizes; the drawing brings its own background either way
  for (const t of [16, 24, 32, 48, 256]) {
    const png = await draw(t, t, plated(t));
    save(assets, `Square44x44Logo.targetsize-${t}.png`, png);
    save(assets, `Square44x44Logo.targetsize-${t}_altform-unplated.png`, png);
  }
  save(path.join(root, 'art'), 'catalog.png', await draw(360, 360, plated(360)));

  const win = [];
  for (const t of [16, 20, 24, 32, 40, 48, 64, 128, 256]) win.push([t, await draw(t, t, plated(t))]);
  save(path.join(root, 'sync', 'windows'), 'icon.ico', ico(win));

  const apple = [];
  for (const [type, t] of [['icp4', 16], ['icp5', 32], ['ic11', 32], ['ic12', 64], ['ic07', 128], ['ic13', 256],
    ['ic08', 256], ['ic14', 512], ['ic09', 512], ['ic10', 1024]]) apple.push([type, await draw(t, t, mac(t))]);
  save(path.join(root, 'sync', 'mac'), 'icon.icns', icns(apple));
  await browser.close();
})();
