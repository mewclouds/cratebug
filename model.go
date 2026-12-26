package main

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"
)

type Folder int

const (
	Root Folder = iota
	Characters
	Interface
	Audio
	customFolder Folder = 100
)

func (f Folder) label() string {
	switch f {
	case Root:
		return "Library root"
	case Characters:
		return "Characters"
	case Interface:
		return "Interface"
	case Audio:
		return "Audio"
	}
	return "Folder"
}

type folderNode struct {
	ID     Folder
	Parent Folder
	Name   string
}

type Folders struct {
	nodes []folderNode
	next  Folder
}

func (f *Folders) node(id Folder) *folderNode {
	for i := range f.nodes {
		if f.nodes[i].ID == id {
			return &f.nodes[i]
		}
	}
	return nil
}

func (f *Folders) name(id Folder) string {
	if node := f.node(id); node != nil {
		return node.Name
	}
	return id.label()
}

func (f *Folders) path(id Folder) string {
	return f.pathWith(id, f.name)
}

// displayName strips Nexus download metadata for labels only. Operations must
// keep using name so they address the real folder on disk.
func (f *Folders) displayName(id Folder) string {
	if node := f.node(id); node != nil {
		return folderLabel(node.Name)
	}
	return id.label()
}

func (f *Folders) displayPath(id Folder) string {
	return f.pathWith(id, f.displayName)
}

func (f *Folders) pathWith(id Folder, name func(Folder) string) string {
	parts := []string{name(id)}
	node := f.node(id)
	for node != nil {
		parent := f.node(node.Parent)
		if parent == nil {
			break
		}
		parts = append([]string{name(parent.ID)}, parts...)
		node = parent
	}
	return strings.Join(parts, " / ")
}

// folderLabel removes the download metadata Nexus Mods appends to archive
// names: "{name} {modID} {version} {timestamp} {slug}". The slug is optional
// because Nexus plans to drop it, and it was absent before the timestamp was
// added. The version cannot contain hyphens so it never matches the timestamp.
var (
	nexusDatedName = regexp.MustCompile(`^(.+)\s+\d+\s+[0-9A-Za-z._+]+\s+\d{4}-\d{2}-\d{2}T\d{2}-\d{2}(?:-\d{2})?Z(?:\s+[A-Za-z0-9]{9})?$`)
	nexusSlugName  = regexp.MustCompile(`^(.+)\s+\d+\s+[0-9A-Za-z._+]+\s+([A-Za-z0-9]{9})$`)
)

func folderLabel(name string) string {
	if match := nexusDatedName.FindStringSubmatch(name); match != nil {
		return strings.TrimSpace(match[1])
	}
	if match := nexusSlugName.FindStringSubmatch(name); match != nil && strings.ContainsAny(match[2], "0123456789") && strings.ContainsAny(match[2], "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ") {
		return strings.TrimSpace(match[1])
	}
	return name
}

func (f *Folders) contains(ancestor, item Folder) bool {
	for {
		if item == ancestor {
			return true
		}
		node := f.node(item)
		if node == nil {
			return false
		}
		item = node.Parent
	}
}

type folderOption struct {
	ID   Folder
	Path string
}

func (f *Folders) options() []folderOption {
	options := make([]folderOption, 0, len(f.nodes)+1)
	for _, node := range f.nodes {
		options = append(options, folderOption{node.ID, f.path(node.ID)})
	}
	sort.SliceStable(options, func(i, j int) bool {
		return strings.ToLower(options[i].Path) < strings.ToLower(options[j].Path)
	})
	return append([]folderOption{{Root, f.path(Root)}}, options...)
}

type folderEntry struct {
	ID    Folder
	Depth int
}

func (f *Folders) visible(expanded map[Folder]bool) []folderEntry {
	entries := []folderEntry{{Root, 0}}
	var walk func(parent Folder, depth int)
	walk = func(parent Folder, depth int) {
		var siblings []folderNode
		for _, node := range f.nodes {
			if node.Parent == parent {
				siblings = append(siblings, node)
			}
		}
		sort.SliceStable(siblings, func(i, j int) bool {
			return strings.ToLower(siblings[i].Name) < strings.ToLower(siblings[j].Name)
		})
		for _, node := range siblings {
			entries = append(entries, folderEntry{node.ID, depth})
			if expanded[node.ID] {
				walk(node.ID, depth+1)
			}
		}
	}
	walk(Root, 0)
	return entries
}

func (f *Folders) hasChildren(id Folder) bool {
	for _, node := range f.nodes {
		if node.Parent == id {
			return true
		}
	}
	return false
}

func (f *Folders) branch(folder Folder) map[Folder]bool {
	branch := map[Folder]bool{}
	for _, node := range f.nodes {
		if f.contains(folder, node.ID) {
			branch[node.ID] = true
		}
	}
	return branch
}

type folderAction int

const (
	folderNew folderAction = iota
	folderRename
	folderMove
	folderDelete
)

func (a folderAction) title() string {
	return [...]string{"New folder", "Rename folder", "Move folder", "Delete folder"}[a]
}

type Mod struct {
	ID              int
	Name            string
	Subtitle        string
	Folder          Folder
	Category        string
	Size            string
	Portrait        string
	Hero            string
	Description     string
	InspectionIssue string
	Enabled         bool
	Priority        int
	Tags            string
	Classic         bool
	Incomplete      bool
	Conflict        bool
	Ambiguous       bool
	Orphaned        bool
	Encrypted       bool
}

func (m *Mod) bundleType() string {
	if m.Classic {
		return "Classic"
	}
	return "IoStore"
}

func (m *Mod) resolvedPortrait() string {
	if hasPortrait(m.Portrait) {
		return m.Portrait
	}
	if hasPortrait(m.Hero) {
		return m.Hero
	}
	return ""
}

type bundleFile struct {
	Name    string
	Present bool
}

func (m *Mod) bundleFileRows() []bundleFile {
	var stem strings.Builder
	underscore := false
	for _, character := range m.Name {
		if character < 128 && (unicode.IsLetter(character) || unicode.IsDigit(character)) {
			stem.WriteRune(character)
			underscore = false
		} else if !underscore {
			stem.WriteByte('_')
			underscore = true
		}
	}
	if !underscore {
		stem.WriteByte('_')
	}
	fmt.Fprintf(&stem, "%d_P", m.Priority)
	pak := ".pak"
	if !m.Enabled {
		pak = ".pak_crateoff"
	}
	if m.Classic {
		return []bundleFile{{stem.String() + pak, true}}
	}
	return []bundleFile{
		{stem.String() + pak, true},
		{stem.String() + ".utoc", true},
		{stem.String() + ".ucas", !m.Incomplete},
	}
}

func (m *Mod) stateLabel() string {
	if m.Enabled {
		return "Enabled"
	}
	return "Disabled"
}

func (m *Mod) megabytes() float64 {
	value, _ := strconv.ParseFloat(strings.TrimSuffix(m.Size, " MB"), 64)
	return value
}

func (m *Mod) tagList() []string {
	var tags []string
	for _, tag := range strings.Split(m.Tags, ",") {
		if tag = strings.TrimSpace(tag); tag != "" {
			tags = append(tags, tag)
		}
	}
	return tags
}

func (m *Mod) hasTag(wanted string) bool {
	for tag := range strings.SplitSeq(m.Tags, ",") {
		if strings.EqualFold(strings.TrimSpace(tag), wanted) {
			return true
		}
	}
	return false
}

func libraryTags(mods []Mod) []string {
	names := map[string]string{}
	for i := range mods {
		for _, tag := range mods[i].tagList() {
			key := strings.ToLower(tag)
			if _, exists := names[key]; !exists {
				names[key] = tag
			}
		}
	}
	var tags []string
	for _, name := range names {
		tags = append(tags, name)
	}
	sort.Slice(tags, func(i, j int) bool { return strings.ToLower(tags[i]) < strings.ToLower(tags[j]) })
	return tags
}

type Page int

const (
	PageLibrary Page = iota
	PageSettings
)

type scopeKind int

const (
	scopeAll scopeKind = iota
	scopeConflicts
	scopeFolder
)

type Scope struct {
	Kind   scopeKind
	Folder Folder
}

func (s Scope) includes(item *Mod, folders *Folders) bool {
	switch s.Kind {
	case scopeConflicts:
		return item.Conflict
	case scopeFolder:
		if s.Folder == Root {
			return item.Folder == Root
		}
		return folders.contains(s.Folder, item.Folder)
	}
	return true
}

func (s Scope) title(folders *Folders) string {
	switch s.Kind {
	case scopeConflicts:
		return "Conflicts"
	case scopeFolder:
		return folders.path(s.Folder)
	}
	return "All mods"
}

type StateFilter int

const (
	stateAll StateFilter = iota
	stateEnabled
	stateDisabled
	stateNeedsAttention
)

var stateFilters = []StateFilter{stateAll, stateEnabled, stateDisabled, stateNeedsAttention}

func (f StateFilter) label() string {
	return [...]string{"All", "Enabled", "Disabled", "Needs attention"}[f]
}

func (f StateFilter) includes(item *Mod, duplicate bool) bool {
	switch f {
	case stateEnabled:
		return item.Enabled
	case stateDisabled:
		return !item.Enabled
	case stateNeedsAttention:
		return item.Incomplete || item.Conflict || item.InspectionIssue != "" || duplicate
	}
	return true
}

var categoryFilters = []string{"All categories", "Audio", "Blueprint", "Mesh", "Movies", "Static Mesh", "Text", "Texture", "UI", "Uncategorized", "Unknown", "VFX"}

type Order int

const (
	orderLibrary Order = iota
	orderName
	orderNameReversed
	orderCharacter
	orderCategory
	orderCategoryReversed
	orderEnabled
	orderDisabled
	orderPriority
	orderPriorityReversed
	orderSize
	orderSizeReversed
)

var orders = []Order{orderLibrary, orderName, orderNameReversed, orderCharacter, orderCategory, orderCategoryReversed, orderEnabled, orderDisabled, orderPriority, orderPriorityReversed, orderSize, orderSizeReversed}

func (o Order) label() string {
	return [...]string{
		"Library order", "Name A to Z", "Name Z to A", "Character A to Z", "Category A to Z", "Category Z to A",
		"Enabled first", "Disabled first", "Priority · high to low", "Priority · low to high",
		"Largest first", "Smallest first",
	}[o]
}

func duplicateIDs(mods []Mod) map[int]bool {
	counts := map[string]int{}
	for i := range mods {
		counts[strings.ToLower(strings.TrimSpace(mods[i].Name))]++
	}
	duplicates := map[int]bool{}
	for i := range mods {
		if counts[strings.ToLower(strings.TrimSpace(mods[i].Name))] > 1 {
			duplicates[mods[i].ID] = true
		}
	}
	return duplicates
}

type view struct {
	Scope    Scope
	State    StateFilter
	Category int
	Order    Order
	Query    string
	Tag      string
}

// visibleMods returns indexes into mods, filtered and ordered for the view.
func visibleMods(mods []Mod, folders *Folders, duplicates map[int]bool, v view) []int {
	query := strings.ToLower(strings.TrimSpace(v.Query))
	var visible []int
	for i := range mods {
		item := &mods[i]
		if !v.Scope.includes(item, folders) || !v.State.includes(item, duplicates[item.ID]) {
			continue
		}
		if v.Category != 0 && item.Category != categoryFilters[v.Category] {
			continue
		}
		if v.Tag != "" && !item.hasTag(v.Tag) {
			continue
		}
		if query != "" {
			found := false
			for _, field := range []string{item.Name, item.Subtitle, item.Tags, item.Category, folders.name(item.Folder)} {
				if strings.Contains(strings.ToLower(field), query) {
					found = true
					break
				}
			}
			if !found {
				continue
			}
		}
		visible = append(visible, i)
	}
	less := func(compare func(a, b *Mod) bool) {
		sort.SliceStable(visible, func(i, j int) bool { return compare(&mods[visible[i]], &mods[visible[j]]) })
	}
	switch v.Order {
	case orderName:
		less(func(a, b *Mod) bool { return strings.ToLower(a.Name) < strings.ToLower(b.Name) })
	case orderNameReversed:
		less(func(a, b *Mod) bool { return strings.ToLower(a.Name) > strings.ToLower(b.Name) })
	case orderCharacter:
		less(func(a, b *Mod) bool {
			if a.Subtitle != b.Subtitle {
				return a.Subtitle < b.Subtitle
			}
			return a.Name < b.Name
		})
	case orderCategory:
		less(func(a, b *Mod) bool { return a.Category < b.Category })
	case orderCategoryReversed:
		less(func(a, b *Mod) bool { return a.Category > b.Category })
	case orderEnabled:
		less(func(a, b *Mod) bool { return a.Enabled && !b.Enabled })
	case orderDisabled:
		less(func(a, b *Mod) bool { return !a.Enabled && b.Enabled })
	case orderPriority:
		less(func(a, b *Mod) bool { return a.Priority > b.Priority })
	case orderPriorityReversed:
		less(func(a, b *Mod) bool { return a.Priority < b.Priority })
	case orderSize:
		less(func(a, b *Mod) bool { return a.megabytes() > b.megabytes() })
	case orderSizeReversed:
		less(func(a, b *Mod) bool { return a.megabytes() < b.megabytes() })
	}
	return visible
}
