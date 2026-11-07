// Package web holds the support workspace UI: one HTML page, plain CSS and JS, no build step.
package web

import "embed"

// FS holds index.html, app.js and style.css.
//
//go:embed index.html app.js style.css
var FS embed.FS
