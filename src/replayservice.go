package main

import (
	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/ChristianWSmith/spectra/internal/store"
)

// ReplayService is the M2 frontend surface for the tactical replay. Bulk
// position bytes do NOT go through here — they ride the asset-server HTTP
// route /api/sidecar/<matchID>/positions (Range-capable, decompressed
// server-side) because bound []byte calls are base64-inflated.
// This service carries the small control-plane data: meta. (The landmark
// feed itself is composed client-side from the source-specific reads —
// MatchService.GetEvents / GetChat / LibraryService.GetGenericEvents —
// see frontend lib/replay/landmarks.js; there is no separate landmark
// query.)

// ReplayService serves replay meta.
type ReplayService struct {
	st  *store.Store
	app *application.App
}
