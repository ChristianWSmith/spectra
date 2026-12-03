# Career report — {{.Name}} ({{.SteamID}})

{{range .Sections}}{{if .Level}}{{heading .Level}} {{.Title}}

{{end}}{{if .Text}}{{.Text}}

{{end}}{{if .Rows}}| {{join .Header}} |
| {{dashes .Header}} |
{{range .Rows}}| {{join .}} |
{{end}}
{{end}}{{end}}---

Generated {{.GeneratedAt}} by Spectra from the local library.
