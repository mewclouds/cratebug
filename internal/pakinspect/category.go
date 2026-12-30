package pakinspect

import "strings"

var contentRootPrefixes = []string{"Marvel/Content/Marvel/", "/Game/Marvel/"}

// ClassifyCategory assigns a primary mod category based on its internal asset paths.
func ClassifyCategory(paths []string) string {
	var c categoryFlags
	for _, path := range paths {
		c.observe(path)
	}
	return c.category()
}

type categoryFlags struct {
	hasSkeletalMesh bool
	hasStaticMesh   bool
	hasTexture      bool
	hasMaterial     bool
	hasAudio        bool
	hasUI           bool
	hasMovies       bool
	hasText         bool
	hasBlueprint    bool
}

func (c *categoryFlags) observe(path string) {
	rawLower := strings.ToLower(path)
	stripped := path
	for _, prefix := range contentRootPrefixes {
		if strings.HasPrefix(stripped, prefix) {
			stripped = stripped[len(prefix):]
			break
		}
	}

	pathLower := strings.ToLower(stripped)
	filenameLower := pathLower
	if slash := strings.LastIndexByte(pathLower, '/'); slash >= 0 {
		filenameLower = pathLower[slash+1:]
	}

	isUasset := strings.HasSuffix(filenameLower, ".uasset") || !strings.Contains(filenameLower, ".")

	if strings.HasPrefix(filenameLower, "sk_") && isUasset {
		c.hasSkeletalMesh = true
	}
	if strings.HasPrefix(filenameLower, "sm_") && isUasset {
		c.hasStaticMesh = true
	}
	if strings.HasPrefix(filenameLower, "t_") && isUasset {
		c.hasTexture = true
	}
	if strings.HasPrefix(filenameLower, "mi_") && (strings.Contains(pathLower, "/vfx/") || strings.HasPrefix(pathLower, "vfx/") || strings.Contains(rawLower, "/vfx/")) {
		c.hasMaterial = true
	}
	if strings.Contains(pathLower, "wwiseaudio") || strings.Contains(rawLower, "wwiseaudio") {
		c.hasAudio = true
	}
	if strings.Contains(pathLower, "/ui/") || strings.HasPrefix(pathLower, "ui/") || strings.Contains(rawLower, "/ui/") {
		c.hasUI = true
	}
	if strings.Contains(pathLower, "/movies/") || strings.HasPrefix(pathLower, "movies/") || strings.Contains(rawLower, "/movies/") ||
		strings.HasSuffix(pathLower, ".bik") || strings.HasSuffix(pathLower, ".mp4") {
		c.hasMovies = true
	}
	if strings.Contains(pathLower, "/stringtable/") || strings.HasPrefix(pathLower, "stringtable/") || strings.Contains(rawLower, "/stringtable/") ||
		strings.Contains(pathLower, "/data/stringtable/") {
		c.hasText = true
	}

	stem := filenameLower
	if dot := strings.LastIndexByte(filenameLower, '.'); dot >= 0 {
		stem = filenameLower[:dot]
	}
	isBlueprintName := strings.HasPrefix(filenameLower, "bp_") || strings.HasSuffix(stem, "_c") || strings.HasSuffix(stem, "bp")
	if (isBlueprintName || strings.Contains(pathLower, "/blueprints/")) && isUasset {
		c.hasBlueprint = true
	}
}

func (c *categoryFlags) category() string {
	pureContent := !c.hasSkeletalMesh && !c.hasStaticMesh && !c.hasTexture && !c.hasMaterial
	switch {
	case c.hasAudio && pureContent:
		return "Audio"
	case c.hasMovies && pureContent:
		return "Movies"
	case c.hasUI && pureContent:
		return "UI"
	case c.hasSkeletalMesh:
		return "Mesh"
	case c.hasStaticMesh:
		return "Static Mesh"
	case c.hasMaterial:
		return "VFX"
	case c.hasAudio:
		return "Audio"
	case c.hasTexture:
		return "Texture"
	case c.hasBlueprint:
		return "Blueprint"
	case c.hasText:
		return "Text"
	default:
		return "Unknown"
	}
}
