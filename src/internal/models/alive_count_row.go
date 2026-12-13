package models

// AliveCount is one round_alive_counts row (analytics.AliveCounts): the players
// of Side alive at Tick of Round, after the counting kill at Tick. Seq is the
// lowest counting death seq at Tick (the kill the row was read at).
type AliveCount struct {
	Round int
	Tick  int
	Seq   int
	Side  string
	Alive int
}
