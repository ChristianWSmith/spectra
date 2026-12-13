package analytics

import (
	"database/sql"

	"github.com/ChristianWSmith/spectra/internal/store"
	"github.com/ChristianWSmith/spectra/internal/thresholds"
)

// AimFacts is the AimFacts derivation's writer for one match: the knob-free aim facts
// (store.ReplaceAimFactsTx). It reads the two game constants it binds and the weapons' max run
// speeds the counter-strafe judgement compares against (Config.WeaponSpeeds, InWeaponSpeeds).
func AimFacts(tx *sql.Tx, matchID int64, cfg Config) error {
	return store.ReplaceAimFactsTx(tx, matchID, store.AimFactConsts{
		CounterStrafeFraction: thresholds.CounterStrafeFraction,
		DefaultRate:           thresholds.UtilDefaultTickRate,
		WeaponSpeeds:          cfg.WeaponSpeeds,
	})
}

// AimRules is the AimRules derivation's writer for one match: the knob-dependent rule
// outcomes (store.ReplaceAimRulesTx) under the config's five aim values.
func AimRules(tx *sql.Tx, matchID int64, cfg Config) error {
	return store.ReplaceAimRulesTx(tx, matchID, store.AimRuleKnobs{
		EngageWindowMS: cfg.AimEngageWindowMS,
		ShotConeDeg:    cfg.AimShotConeDeg,
		TTKGraceMS:     cfg.AimTTKGraceMS,
		BurstGapMS:     cfg.BurstGapMS,
		BurstMinShots:  cfg.BurstMinShots,
	})
}
