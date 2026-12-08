package floors

// march rasterizes the walkable surfaces of the input onto the lattice. The
// caller then asks which surfaces are standable (Analysis.standable) and
// builds the floors from them (build). Dropping the faces the keeper rejects
// is switchable: the tests compare a build that drops geometry against one
// that only skips cells.
func march(in Input, dropFaces bool) (*Analysis, error) {
	a := &Analysis{Meshes: in.Meshes, keep: in.Keep}
	hulls := in.Hulls
	if in.Keep != nil && dropFaces {
		a.Meshes, a.triOrig, hulls, a.hullOrig = dropUnkept(in.Keep, in.Meshes, in.Hulls)
	}
	a.hulls = buildHullIndex(hulls)
	if err := a.buildWalkable(); err != nil {
		return nil, err
	}
	return a, nil
}
