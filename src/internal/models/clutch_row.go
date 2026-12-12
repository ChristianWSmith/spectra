package models

// ClutchRecord is one row of the clutches table: a 1vN clutch situation as
// analytics.Clutches derives it (the clutcher is SteamID; Size is the number
// of opponents alive at the start). How is 'won' | 'lost' | 'round' (the
// resolution: a won opposing side, a clutcher's death, or the round end).
// KillTicks is the JSON array text of the clutcher's kill ticks, or 'null'.
type ClutchRecord struct {
	Round     int
	SteamID   string
	Name      string
	Side      string
	Size      int
	StartTick int
	EndTick   int
	How       string
	Won       bool
	Equip     int
	BombState string
	KillTicks string
}
