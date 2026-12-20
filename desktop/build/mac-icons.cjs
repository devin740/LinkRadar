// Run with @resvg/resvg-js installed. ICNS uses lossless PNG representations.
const { Resvg } = require("@resvg/resvg-js"),
  fs = require("node:fs"),
  path = require("node:path");
const save = (name, data) => fs.writeFileSync(path.join(__dirname, name), data);
const svg = (body) =>
  '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1024 1024">' +
  body +
  "</svg>";
const radar = (ink, accent, w = 39) =>
  '<g fill="none" stroke="' +
  ink +
  '" stroke-width="' +
  w +
  '" stroke-linecap="round"><circle cx="512" cy="512" r="319"/><path d="M686 433 A191 191 0 1 1 585 336 M193 512h79 M512 754v77 M614 512h217"/></g><path d="M512 512L776 248" stroke="' +
  accent +
  '" stroke-width="' +
  (w + 7) +
  '" stroke-linecap="round"/><circle cx="512" cy="512" r="58" fill="' +
  accent +
  '"/>';
const tray = svg(
  '<g transform="translate(-153.6 -153.6) scale(1.3)">' +
    radar("#000", "#000", 57) +
    "</g>",
);
const app = svg(
  '<defs><linearGradient id="base" x2=".22" y2="1"><stop stop-color="#39393e"/><stop offset=".52" stop-color="#17171b"/><stop offset="1" stop-color="#070708"/></linearGradient><linearGradient id="beam" x2="1" y2=".33"><stop stop-color="#ff641a" stop-opacity=".02"/><stop offset="1" stop-color="#ff641a" stop-opacity=".62"/></linearGradient><linearGradient id="hot" x2="1" y2="1"><stop stop-color="#ffae4b"/><stop offset="1" stop-color="#ff4e0a"/></linearGradient></defs><rect x="100" y="112" width="824" height="824" rx="188" fill="#000" opacity=".14"/><rect x="100" y="100" width="824" height="824" rx="188" fill="url(#base)" stroke="#45454b" stroke-width="4"/><path d="M512 512V197 A315 315 0 0 1 735 289Z" fill="url(#beam)"/>' +
    radar("#fafafa", "url(#hot)") +
    '<circle cx="738" cy="669" r="23" fill="#ff7629"/>',
);
const png = (s, width) =>
  new Resvg(s, { fitTo: { mode: "width", value: width } }).render().asPng();
const block = (type, data) => {
  const buf = Buffer.alloc(8);
  buf.write(type);
  buf.writeUInt32BE(data.length + 8, 4);
  return Buffer.concat([buf, data]);
};
const sizes = {
  icp4: 16,
  icp5: 32,
  icp6: 64,
  ic07: 128,
  ic08: 256,
  ic09: 512,
  ic10: 1024,
  ic11: 32,
  ic12: 64,
  ic13: 256,
  ic14: 512,
};
save(
  "LinkRadar.icns",
  block(
    "icns",
    Buffer.concat(
      Object.entries(sizes).map(([id, n]) => block(id, png(app, n))),
    ),
  ),
);
save("../mac-tray.png", png(tray, 44));
save("../mac-icon.png", png(app, 512));
