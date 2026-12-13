package analytics

import "github.com/ChristianWSmith/spectra/internal/models"

// The death-drop rule (the pure inference, moved verbatim from extract/drops.go):
// the DeathDrops derivation runs it over the stored death facts.

// InventoryItem is one entry of the victim's inventory as the drop rule
// reads it: canonical name (EquipmentType.String() — the same spelling
// events.weapon carries) plus the gun's magazine/reserve ammo AT DEATH
// ("dropped weapons track their ammo/mag state" — authoritative on the
// weapon_drop row; util carries no ammo, so its fields stay 0).
type InventoryItem struct {
	Name    string
	Mag     int
	Reserve int
}

// DropDecision is one inferred drop: the canonical weapon name, its
// detail_json cat ("gun"|"util"|"kit"), and the gun's ammo (0/0 for
// util and kit — neither carries ammo).
type DropDecision struct {
	Name    string
	Cat     string
	Mag     int
	Reserve int
}

// InferDeathDrops applies the drop rules above to the victim's
// inventory (inventory order = pl.Weapons() order), this round's
// last-held util ("" = never equipped one this round) and the victim's
// defuse-kit possession at the kill tick (hasKit — kit is NOT inventory
// data: it lives in the pawn's m_pItemServices.m_bHasDefuser, so the
// handler reads it beside the characterized inventory read; drops.go's
// header). Returns 0–3 decisions: a gun (first primary → first
// secondary → none), at most one util, and a kit when the victim had
// one. Pure — unit-tested by drops_test.go.
func InferDeathDrops(inv []InventoryItem, lastHeldUtil string, hasKit bool, prices map[string]int) []DropDecision {
	var out []DropDecision

	// Gun: same first-primary / first-secondary scan semantics as
	// extract.scanWeapons (first primary wins wherever it sits; the
	// sidearm only qualifies when no primary exists).
	gun := ""
	for _, it := range inv {
		if models.IsPrimaryWeapon(it.Name) {
			gun = it.Name
			break
		}
	}
	if gun == "" {
		for _, it := range inv {
			if models.IsSecondaryWeapon(it.Name) {
				gun = it.Name
				break
			}
		}
	}
	if gun != "" {
		// Ammo at death: the matching inventory entry's mag/reserve
		// (missing entry — impossible for `gun` unless the name came
		// from nowhere — reads 0, never guessed).
		var mag, reserve int
		for _, it := range inv {
			if it.Name == gun {
				mag, reserve = it.Mag, it.Reserve
				break
			}
		}
		out = append(out, DropDecision{Name: gun, Cat: "gun", Mag: mag, Reserve: reserve})
	}

	// Util: candidates = the util items actually in the inventory.
	// Last-held wins if it is among them; else the most expensive
	// (inventory order breaks price ties); else nothing — a victim with
	// no util drops none.
	var utils []InventoryItem
	for _, it := range inv {
		if models.IsUtilityWeapon(it.Name) {
			utils = append(utils, it)
		}
	}
	if len(utils) > 0 {
		best := utils[0]
		for _, it := range utils {
			if it.Name == lastHeldUtil {
				best = it
				break // last-held util beats price, first same-name entry wins
			}
		}
		// The price tiebreak needs every candidate priced: with one unpriced
		// the most expensive is unknown, so no util drop is inferred (never a
		// guess, never a $0 grenade).
		priced := true
		for _, it := range utils {
			if p, ok := prices[it.Name]; !ok || p <= 0 {
				priced = false
			}
		}
		if best.Name != lastHeldUtil && priced {
			for _, it := range utils[1:] {
				if prices[it.Name] > prices[best.Name] {
					best = it
				}
			}
		}
		if best.Name == lastHeldUtil || priced {
			out = append(out, DropDecision{Name: best.Name, Cat: "util"})
		}
	}

	// Kit (models.IsKit): the ONE decision that does NOT read the
	// inventory — a kit is never in Weapons() (demoinfocs puts it in
	// m_pItemServices.m_bHasDefuser, like helmet), so the handler passes
	// the possession bit it reads at the kill tick. No ammo fields (a kit
	// has no mag/reserve — the decision keeps 0/0, and agg.kill stamps
	// mag/reserve only for cat "gun"), no side check here (only a CT can
	// ever hold one; a true hasKit on a T is impossible evidence, not a
	// guess this pure rule can make). Appended LAST so the gun → util
	// decision order above — and every existing expectation over it — is
	// untouched; each decision is its own stored row, so the order never
	// changes WHAT is emitted, only the slice's layout.
	if hasKit {
		out = append(out, DropDecision{Name: models.DefuseKitName, Cat: "kit"})
	}
	return out
}
