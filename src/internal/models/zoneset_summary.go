package models

import "time"

// ZoneSetSummary is one row of the zone set list: a set without its zones, plus whether the set is
// the one its map uses (in use). Active is resolved in the store: the map's selection, else its
// extracted set when the map has no selection.
type ZoneSetSummary struct {
	ID        int64     `json:"id"`
	Name      string    `json:"name"`
	Map       string    `json:"map"`
	Origin    string    `json:"origin"`
	PluginID  string    `json:"pluginId"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
	Edited    bool      `json:"edited"`
	Active    bool      `json:"active"`
}
