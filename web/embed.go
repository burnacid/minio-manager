// Package web embeds the built frontend (web/dist, produced by `npm run build`).
package web

import "embed"

// Dist holds the compiled single-page app.
//
//go:embed all:dist
var Dist embed.FS
