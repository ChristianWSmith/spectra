package data

// WeaponStats is one concrete weapon's movement numbers as read from the CS2
// install. Both values are the unscoped (index 0) entries of the weapon's
// m_flMaxSpeed and m_flInaccuracyMove arrays, after _base inheritance.
type WeaponStats struct {
	MaxRunSpeed    float32 `json:"max_run_speed"`
	MoveInaccuracy float32 `json:"move_inaccuracy"`
}
