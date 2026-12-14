package library

import (
	"sort"
	"strings"
)

// ConflictParticipant is one enabled mod's role in a conflict group: its
// snapshot entry index, its parsed priority, and the internal paths it
// shares with at least one other participant.
type ConflictParticipant struct {
	Entry        int
	Priority     int
	PriorityKind string
	Paths        []string
}

// A ConflictGroup connects enabled mods through shared paths, including indirect matches.
// "same_priority" means all participants have the same priority kind and value.
type ConflictGroup struct {
	Participants []ConflictParticipant
	Relationship string
	PathCount    int
}

// priorityOf parses the filename priority conventions: a leading bang is
// explicit priority zero, seven or more trailing nines before _P are
// priority nines-6, anything else is unmarked priority zero.
func priorityOf(stem string) (string, int) {
	if strings.HasPrefix(stem, "!") {
		return "leading_bang", 0
	}
	if strings.HasSuffix(stem, "_P") {
		base := strings.TrimSuffix(stem, "_P")
		if cut := strings.LastIndexByte(base, '_'); cut >= 0 {
			digits := base[cut+1:]
			if len(digits) >= 7 && strings.Trim(digits, "9") == "" {
				return "trailing_nines", len(digits) - 6
			}
		}
	}
	return "none", 0
}

func normalizedPaths(listing []string) []string {
	seen := map[string]bool{}
	var paths []string
	for _, raw := range listing {
		path := strings.ToLower(strings.TrimLeft(raw, "/"))
		for strings.HasPrefix(path, "../") {
			path = path[3:]
		}
		if suffix, game := strings.CutPrefix(path, "game/"); game {
			// The mount alias and physical content root name the same asset.
			path = "marvel/content/" + suffix
		}
		name := path[strings.LastIndexByte(path, '/')+1:]
		if name == "" || name == "chunknames" || name == "patched_files" || name == ".cratebug-companion-stub" || seen[path] {
			continue
		}
		seen[path] = true
		paths = append(paths, path)
	}
	sort.Strings(paths)
	return paths
}

// findConflicts marks per-entry shared-path counts and builds conflict
// groups. It also counts enabled entries whose listings are incomplete
// (unavailable) instead of silently omitting them from comparisons.
func findConflicts(entries []Entry, listings [][]string) ([]ConflictGroup, int) {
	normalized := make([][]string, len(entries))
	index := map[string][]int{}
	unavailable := 0
	for entryIndex := range entries {
		if !entries[entryIndex].Enabled {
			continue
		}
		if !entries[entryIndex].PathsComplete {
			unavailable++
		}
		normalized[entryIndex] = normalizedPaths(listings[entryIndex])
		for _, path := range normalized[entryIndex] {
			index[path] = append(index[path], entryIndex)
		}
	}
	sharedByEntry := make([][]string, len(entries))
	for path, owners := range index {
		if len(owners) < 2 {
			continue
		}
		for _, owner := range owners {
			entries[owner].ConflictCount++
			if entries[owner].SharedAsset == "" || path < entries[owner].SharedAsset {
				entries[owner].SharedAsset = path
			}
			sharedByEntry[owner] = append(sharedByEntry[owner], path)
		}
	}
	// Union-find over enabled entries sharing a path.
	parent := make([]int, len(entries))
	for i := range parent {
		parent[i] = i
	}
	var find func(int) int
	find = func(x int) int {
		for parent[x] != x {
			parent[x] = parent[parent[x]]
			x = parent[x]
		}
		return x
	}
	for _, owners := range index {
		for _, owner := range owners[1:] {
			ra, rb := find(owners[0]), find(owner)
			if ra != rb {
				parent[rb] = ra
			}
		}
	}
	components := map[int][]int{}
	for entryIndex := range entries {
		if !entries[entryIndex].Enabled || len(sharedByEntry[entryIndex]) == 0 {
			continue
		}
		root := find(entryIndex)
		components[root] = append(components[root], entryIndex)
	}
	var groups []ConflictGroup
	for _, members := range components {
		sort.Ints(members)
		shared := map[string]bool{}
		for _, member := range members {
			for _, path := range sharedByEntry[member] {
				shared[path] = true
			}
		}
		group := ConflictGroup{Relationship: "same_priority", PathCount: len(shared)}
		kind0, value0 := priorityOf(entries[members[0]].Name)
		for _, member := range members {
			kind, value := priorityOf(entries[member].Name)
			if kind != kind0 || value != value0 {
				group.Relationship = "cross_priority"
			}
			paths := append([]string{}, sharedByEntry[member]...)
			sort.Strings(paths)
			group.Participants = append(group.Participants, ConflictParticipant{Entry: member, Priority: value, PriorityKind: kind, Paths: paths})
		}
		groups = append(groups, group)
	}
	sort.Slice(groups, func(i, j int) bool {
		return groups[i].Participants[0].Entry < groups[j].Participants[0].Entry
	})
	return groups, unavailable
}
