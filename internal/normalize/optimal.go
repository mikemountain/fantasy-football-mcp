package normalize

import (
	"math"
	"strings"
)

// PlayerScore represents a rostered player's weekly points and eligible positions.
type PlayerScore struct {
	PlayerID  string
	Points    float64
	Positions []string
}

// SlotAcceptsPosition reports whether a starter slot type (e.g. "QB", "FLEX", "SUPER_FLEX")
// can be filled by a player with the given position.
func SlotAcceptsPosition(slotType, pos string) bool {
	slot := strings.ToUpper(strings.TrimSpace(slotType))
	p := strings.ToUpper(strings.TrimSpace(pos))
	if slot == "" || p == "" {
		return false
	}

	switch slot {
	case "FLEX":
		return p == "RB" || p == "WR" || p == "TE"
	case "SUPER_FLEX":
		return p == "QB" || p == "RB" || p == "WR" || p == "TE"
	case "WRRB_FLEX":
		return p == "WR" || p == "RB"
	case "REC_FLEX":
		return p == "WR" || p == "TE"
	case "IDP_FLEX":
		return p == "DL" || p == "LB" || p == "DB"
	default:
		return slot == p
	}
}

// SlotAcceptsPlayer reports whether any of a player's eligible positions satisfies slotType.
func SlotAcceptsPlayer(slotType string, positions []string) bool {
	for _, pos := range positions {
		if SlotAcceptsPosition(slotType, pos) {
			return true
		}
	}
	return false
}

// ComputeOptimalPoints computes the maximum legal starting lineup score achievable from
// roster against starterSlotTypes using exact maximum-weight bipartite matching.
//
// It handles arbitrary combinations of dedicated slots (QB, RB, WR, TE, K, DEF),
// FLEX (RB/WR/TE), SUPER_FLEX (QB/RB/WR/TE), and multi-position players.
// Only non-empty starter slots (slotType != "BN") are considered; matching maximizes
// the number of filled legal starter slots first and total points second (matching
// Sleeper's Max PF / ppts semantics).
func ComputeOptimalPoints(starterSlotTypes []string, roster []PlayerScore) float64 {
	// Filter out bench slots if any were passed in.
	slots := make([]string, 0, len(starterSlotTypes))
	for _, s := range starterSlotTypes {
		st := strings.ToUpper(strings.TrimSpace(s))
		if st != "" && st != "BN" {
			slots = append(slots, st)
		}
	}
	if len(slots) == 0 || len(roster) == 0 {
		return 0
	}

	type edge struct {
		to   int
		rev  int
		cap  int
		cost int64
	}

	numSlots := len(slots)
	numPlayers := len(roster)
	src := 0
	slotOffset := 1
	playerOffset := 1 + numSlots
	sink := playerOffset + numPlayers
	numNodes := sink + 1

	graph := make([][]edge, numNodes)
	addEdge := func(u, v, cap int, cost int64) {
		graph[u] = append(graph[u], edge{to: v, rev: len(graph[v]), cap: cap, cost: cost})
		graph[v] = append(graph[v], edge{to: u, rev: len(graph[u]) - 1, cap: 0, cost: -cost})
	}

	const scale = 10000.0

	for i := 0; i < numSlots; i++ {
		addEdge(src, slotOffset+i, 1, 0)
	}
	for j, p := range roster {
		addEdge(playerOffset+j, sink, 1, 0)
		w := int64(math.Round(p.Points * scale))
		for i, slotType := range slots {
			if SlotAcceptsPlayer(slotType, p.Positions) {
				addEdge(slotOffset+i, playerOffset+j, 1, -w)
			}
		}
	}

	const inf int64 = math.MaxInt64 / 4
	dist := make([]int64, numNodes)
	prevNode := make([]int, numNodes)
	prevEdge := make([]int, numNodes)
	inQueue := make([]bool, numNodes)

	var totalCost int64

	for {
		for i := range dist {
			dist[i] = inf
			prevNode[i] = -1
			prevEdge[i] = -1
			inQueue[i] = false
		}
		dist[src] = 0
		queue := make([]int, 0, numNodes)
		queue = append(queue, src)
		inQueue[src] = true

		for head := 0; head < len(queue); head++ {
			u := queue[head]
			inQueue[u] = false
			for ei, e := range graph[u] {
				if e.cap > 0 && dist[u]+e.cost < dist[e.to] {
					dist[e.to] = dist[u] + e.cost
					prevNode[e.to] = u
					prevEdge[e.to] = ei
					if !inQueue[e.to] {
						queue = append(queue, e.to)
						inQueue[e.to] = true
					}
				}
			}
		}

		// Stop when no more starter slots can be legally filled.
		if dist[sink] == inf {
			break
		}

		// Augment 1 unit of flow along the shortest path.
		for v := sink; v != src; v = prevNode[v] {
			u := prevNode[v]
			ei := prevEdge[v]
			graph[u][ei].cap--
			rev := graph[u][ei].rev
			graph[v][rev].cap++
		}
		totalCost += dist[sink]
	}

	return roundTo(float64(-totalCost)/scale, 2)
}
