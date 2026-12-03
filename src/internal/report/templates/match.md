# Match report — {{.Match.Map}}

- Path: {{.Match.Path}}
- Score: **{{.CTName}} {{.Match.ScoreCT}} – {{.Match.ScoreT}} {{.TName}}**
- Rounds: {{.Match.RealRounds}}
- Duration: {{.Match.PlaybackTimeS}} s @ {{.Match.TickRate}} ticks/s
- Imported: {{.Match.ExtractedAt}} (parser {{.Match.ParserVersion}}, {{.Match.ParseMS}} ms)

{{range .Sections}}{{if .Level}}{{heading .Level}} {{.Title}}

{{end}}{{if .Text}}{{.Text}}

{{end}}{{if .Rows}}| {{join .Header}} |
| {{dashes .Header}} |
{{range .Rows}}| {{join .}} |
{{end}}
{{end}}{{end}}---

Generated {{.GeneratedAt}} by Spectra from the local library.
