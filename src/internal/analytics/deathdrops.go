package analytics

import "github.com/ChristianWSmith/spectra/internal/models"

// DeathDrops derives the death_drops rows: the items each killed player dropped
// at that kill, by the death-drop rule (InferDeathDrops) run over the stored
// facts only — the kill event (its position and the victim's last-held utility,
// detail_json held_util) and the victim's death inventory at the kill tick
// (death_inventory: the gun/util/kit items with their ammo). Priced utility
// (cfg.UtilityPrices) decides the util tiebreak; the price table is a declared
// input, so a price change re-derives these rows.
//
// held is each kill's stored last-held utility keyed by the kill's seq (Store
// GetKillHeldUtil; a missing key reads "" = never held one). kills are the kill
// events (kind kill) in seq order; each yields 0–3 rows. Rows are returned in kill
// order, then in the rule's decision order (gun, util, kit).
func DeathDrops(cfg Config, kills []models.Event, inv []models.DeathInventoryItem, held map[int]string) []models.DeathDrop {
	type key struct {
		round int
		tick  int
		steam string
	}
	byKill := make(map[key][]models.DeathInventoryItem)
	for _, it := range inv {
		k := key{it.Round, it.Tick, it.SteamID}
		byKill[k] = append(byKill[k], it)
	}
	var out []models.DeathDrop
	for _, e := range kills {
		if e.Kind != models.EventKill {
			continue
		}
		items := byKill[key{e.Round, e.Tick, e.Victim}]
		var pack []models.InventoryItem
		hasKit := false
		for _, it := range items {
			if it.Kind == "kit" {
				hasKit = true
				continue
			}
			pack = append(pack, models.InventoryItem{Name: it.Item, Mag: it.Mag, Reserve: it.Reserve})
		}
		for _, d := range InferDeathDrops(pack, held[e.Seq], hasKit, cfg.UtilityPrices) {
			row := models.DeathDrop{
				Seq: e.Seq, Round: e.Round, Tick: e.Tick, SteamID: e.Victim,
				Kind: d.Cat, Item: d.Name, X: e.PosX, Y: e.PosY, Z: e.PosZ,
			}
			if d.Cat == "gun" {
				mag, reserve := d.Mag, d.Reserve
				row.Mag, row.Reserve = &mag, &reserve
			}
			out = append(out, row)
		}
	}
	return out
}
