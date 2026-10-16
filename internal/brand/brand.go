// Package brand holds the CODERCOPS look shared by the local page and the
// reports: the logo banner, the robot icon and the colours.
package brand

import (
	_ "embed"
	"encoding/base64"
)

// Banner is the CODERCOPS logo banner (1200x300 JPEG).
//
//go:embed banner.jpg
var Banner []byte

// Icon is the CODERCOPS robot (128x128 PNG), used as the page icon.
//
//go:embed icon.png
var Icon []byte

// Colours from the CODERCOPS logo.
const (
	Navy     = "#0d3a6e" // the logo's navy
	NavyMid  = "#13509a" // buttons and bar starts
	Glow     = "#7fbfea" // the light blue glow
	Charcoal = "#15171b" // the logo's dark background
)

// BannerURI returns the banner as a data: URI for self-contained HTML.
func BannerURI() string { return "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(Banner) }

// IconURI returns the icon as a data: URI.
func IconURI() string { return "data:image/png;base64," + base64.StdEncoding.EncodeToString(Icon) }

// DarkCSS is the shared dark theme for the page and the HTML reports. Pages
// add their own layout rules after it. Printing switches to a light version.
const DarkCSS = `
:root{--bg:#15171b;--panel:#1c1f25;--panel2:#22262d;--line:#2c3139;--fg:#e7ecf2;--muted:#98a3b3;--navy:#0d3a6e;--navy2:#13509a;--glow:#7fbfea;--warn-bg:#36280f;--warn-fg:#f3c37b;--ok-bg:#0f2e1e;--ok-fg:#7fdca6;color-scheme:dark}
*{box-sizing:border-box}
body{margin:0;color:var(--fg);font:15px/1.55 -apple-system,BlinkMacSystemFont,"Segoe UI",Roboto,Helvetica,Arial,sans-serif;
 background:radial-gradient(1100px 520px at 50% -12%,rgba(13,58,110,.55),transparent 70%),var(--bg);background-attachment:fixed;min-height:100vh}
a{color:var(--glow)}
.banner{display:block;width:100%;height:auto;border-radius:16px;border:1px solid var(--line);box-shadow:0 0 40px rgba(127,191,234,.12)}
.panel{background:var(--panel);border:1px solid var(--line);border-radius:14px}
.muted{color:var(--muted)}
h1,h2,h3{color:#f3f6fa}
table{width:100%;border-collapse:collapse;background:var(--panel);border:1px solid var(--line);border-radius:12px;overflow:hidden;font-size:14px}
th,td{text-align:left;padding:8px 12px;border-bottom:1px solid var(--line);vertical-align:top}
th{font-weight:600;color:var(--muted);font-size:12px;text-transform:uppercase;letter-spacing:.04em;background:var(--panel2)}
tr:last-child td{border-bottom:0}
td.n,th.n{text-align:right;font-variant-numeric:tabular-nums;white-space:nowrap}
code{font:12.5px ui-monospace,SFMono-Regular,Menlo,monospace;word-break:break-all;color:#cfe4f5}
.bar{height:8px;background:rgba(127,191,234,.12);border-radius:4px;min-width:60px}.bar i{display:block;height:8px;border-radius:4px;background:linear-gradient(90deg,var(--navy2),var(--glow))}
.pill{display:inline-block;padding:1px 9px;border-radius:999px;background:rgba(127,191,234,.14);color:var(--glow);font-size:12px;font-weight:600}
.pill.warn{background:var(--warn-bg);color:var(--warn-fg)}
.note{background:var(--warn-bg);color:var(--warn-fg);border:1px solid #5a4213;border-radius:12px;padding:10px 14px;margin:8px 0;font-size:14px}
.good{background:var(--ok-bg);color:var(--ok-fg);border:1px solid #1d5a3a;border-radius:12px;padding:10px 14px;margin:8px 0;font-size:14px}
@media print{
 :root{--bg:#fff;--panel:#fff;--panel2:#f2f5f9;--line:#d7dee8;--fg:#0b0c0f;--muted:#4d5766;--warn-bg:#fef0e6;--warn-fg:#7a2e0e;--ok-bg:#e7f6ec;--ok-fg:#05603a;color-scheme:light}
 body{background:#fff}h1,h2,h3{color:#0d3a6e}code{color:#0b0c0f}a{color:#0d3a6e}.banner{box-shadow:none}
}
`
