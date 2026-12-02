package web

import (
	"embed"
	"net/http"
)

//go:embed index.html styles.css app.js logic.mjs favicon.svg
var content embed.FS

func Assets() http.Handler {
	return http.FileServer(http.FS(content))
}
