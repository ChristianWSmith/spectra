package extract

import "github.com/ChristianWSmith/spectra/internal/models"

// deathInventoryRows turns the victim's inventory at the kill tick into the
// death_inventory fact: one row per held item, in inventory order, with the
// kind classified by the weapon helpers (anything that is not a primary,
// secondary or utility item — knife, C4, unknown — is "knife_or_other").
// Mag/reserve are carried for every item but are only meaningful for guns;
// util and knife rows come through with the inventory's own values, which
// dropInventory leaves at 0 for non-ammo items. A held defuse kit is not
// inventory, so it gets its own "kit" row in the slot after the inventory.
func deathInventoryRows(tick, round int, steam string, inv []inventoryItem, hasKit bool) []models.DeathInventoryItem {
	var out []models.DeathInventoryItem
	for i, it := range inv {
		kind := "knife_or_other"
		switch {
		case models.IsPrimaryWeapon(it.name):
			kind = "primary"
		case models.IsSecondaryWeapon(it.name):
			kind = "secondary"
		case models.IsUtilityWeapon(it.name):
			kind = "util"
		}
		row := models.DeathInventoryItem{
			Tick: tick, Round: round, SteamID: steam,
			Slot: i, Kind: kind, Item: it.name,
		}
		if kind == "primary" || kind == "secondary" {
			row.Mag = it.mag
			row.Reserve = it.reserve
		}
		out = append(out, row)
	}
	if hasKit {
		out = append(out, models.DeathInventoryItem{
			Tick: tick, Round: round, SteamID: steam,
			Slot: len(inv), Kind: "kit", Item: models.DefuseKitName,
		})
	}
	return out
}
