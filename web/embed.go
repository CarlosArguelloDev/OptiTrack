package web

import "embed"

// TemplatesFS contiene las plantillas HTML y parciales HTMX embebidas en el binario.
//
//go:embed templates/*.html templates/partials/*.html
var TemplatesFS embed.FS

// StaticFS contiene los archivos estáticos (logo Optibelt, etc.) embebidos en el binario.
//
//go:embed static/*
var StaticFS embed.FS
