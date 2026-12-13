package store

// aimAngleExpr (aim_sql.go) is the one SQL spelling of the aim angle, shared by the AimFacts
// writers (aim_facts.go): the crosshair placement and the first-shot cone read its value.
//
// aimAngleExpr is the angle in degrees between the shooter's view direction and the
// vector from the shooter's eye to the enemy's eye (the canonical aim point, the head).
// It reads one window sample (alias s), its window (alias w) and its encounter (alias
// e). The shooter is p1 when w.p1 = e.shooter. The view direction follows the Source
// convention: yaw is the heading in the horizontal plane and pitch is positive when
// looking down, so forward = (cos p cos y, cos p sin y, -sin p). Sign and units are
// NOT yet verified against a real demo (owner note 2026-11-28): crosshair metrics
// inherit that caveat.
var aimAngleExpr = buildAimAngle()

func buildAimAngle() string {
	side := "w.p1 = e.shooter"
	pick := func(p1, p2 string) string { return "CASE WHEN " + side + " THEN " + p1 + " ELSE " + p2 + " END" }
	me := func(axis string) string { return pick("s.p1_eye_"+axis, "s.p2_eye_"+axis) }
	en := func(axis string) string { return pick("s.p2_eye_"+axis, "s.p1_eye_"+axis) }
	pitch := "(" + pick("s.p1_pitch", "s.p2_pitch") + " * pi() / 180.0)"
	yaw := "(" + pick("s.p1_yaw", "s.p2_yaw") + " * pi() / 180.0)"
	vx := "(" + en("x") + " - " + me("x") + ")"
	vy := "(" + en("y") + " - " + me("y") + ")"
	vz := "(" + en("z") + " - " + me("z") + ")"
	dot := "(cos(" + pitch + ") * cos(" + yaw + ") * " + vx + " + cos(" + pitch + ") * sin(" + yaw + ") * " + vy + " - sin(" + pitch + ") * " + vz + ")"
	norm := "sqrt(" + vx + " * " + vx + " + " + vy + " * " + vy + " + " + vz + " * " + vz + ")"
	return "degrees(acos(MAX(-1.0, MIN(1.0, " + dot + " / NULLIF(" + norm + ", 0)))))"
}
