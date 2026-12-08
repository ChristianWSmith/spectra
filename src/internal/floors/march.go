package floors

// March rasterizes the walkable surfaces of the input onto the lattice. The
// caller then asks which surfaces are standable (Analysis.standable) and
// builds the floors from them (Build).
func March(in Input) (*Analysis, error) {
	a := &Analysis{Meshes: in.Meshes, hulls: buildHullIndex(in.Hulls)}
	if err := a.buildWalkable(); err != nil {
		return nil, err
	}
	return a, nil
}
