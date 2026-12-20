package install

import (
	"slices"
	"strings"
)

// agentsAboutHeading starts the project's own description in AGENTS.md. It
// sits above the unslop block.
const agentsAboutHeading = "## What this repo is"

// agentsSection is one "## " section of AGENTS.md; the preamble before the
// first one has no heading.
type agentsSection struct {
	heading string
	body    []string
}

func agentsSections(lines []string) []agentsSection {
	sections := []agentsSection{{}}
	for _, line := range lines {
		if strings.HasPrefix(line, "## ") {
			sections = append(sections, agentsSection{heading: line})
			continue
		}
		last := &sections[len(sections)-1]
		last.body = append(last.body, line)
	}
	return sections
}

func findAgentsSection(sections []agentsSection, heading string) (agentsSection, bool) {
	for _, section := range sections {
		if section.heading == heading {
			return section, true
		}
	}
	return agentsSection{}, false
}

// migrateAgents moves a legacy AGENTS.md, which has no markers, to the new
// layout: the project's title and "What this repo is" above the unslop block
// from newContent, and everything the project added after it. A line added
// inside one of unslop's sections goes under "## <section> in this repo"; a
// section the project added keeps its place in that order. It compares
// against the legacy version closest to local.
//
// changed lists unslop's lines that local changed or deleted. They can't be
// expressed outside the block, so a non-empty list is a conflict. A line
// unslop itself no longer ships isn't one of them, and a line the project
// added that equals one in the new block isn't kept as an addition: both
// mean the project's copy already moved toward the new release.
func migrateAgents(local []byte, legacyVersions [][]byte, newContent []byte) (migrated []byte, changed []string, err error) {
	newLines := contentLines(newContent)
	start, end, err := agentsMarkers(newLines)
	if err != nil {
		return nil, nil, err
	}
	inNewBlock := map[string]bool{}
	for _, line := range newLines[start+1 : end] {
		inNewBlock[line] = true
	}
	notBlank := func(line string) bool { return strings.TrimSpace(line) != "" }

	baseSections := agentsSections(contentLines(closestVersion(legacyVersions, local)))
	localSections := agentsSections(contentLines(local))

	var top, about []string
	var after [][]string
	for _, section := range localSections {
		baseSection, inBase := findAgentsSection(baseSections, section.heading)
		switch {
		case section.heading == "":
			top = slices.DeleteFunc(slices.Clone(section.body), func(line string) bool { return inNewBlock[line] })
		case section.heading == agentsAboutHeading:
			about = append([]string{section.heading}, section.body...)
		case !inBase:
			after = append(after, append([]string{section.heading}, section.body...))
		default:
			_, matched := matchLines(baseSection.body, section.body)
			added := make([]bool, len(section.body))
			for i, line := range section.body {
				added[i] = notBlank(line) && !matched[i] && !inNewBlock[line]
			}
			if additions := addedLines(section.body, added); len(additions) > 0 {
				heading := section.heading + " in this repo"
				after = append(after, append([]string{heading, ""}, additions...))
			}
		}
	}
	for _, baseSection := range baseSections {
		if baseSection.heading == agentsAboutHeading {
			continue
		}
		section, _ := findAgentsSection(localSections, baseSection.heading)
		matched, _ := matchLines(baseSection.body, section.body)
		for i, line := range baseSection.body {
			if notBlank(line) && !matched[i] && inNewBlock[line] {
				changed = append(changed, line)
			}
		}
	}
	if about == nil {
		newSections := agentsSections(newLines[:start])
		newAbout, _ := findAgentsSection(newSections, agentsAboutHeading)
		about = append([]string{newAbout.heading}, newAbout.body...)
	}

	parts := [][]string{top, about, newLines[start : end+1]}
	parts = append(parts, after...)
	var out []string
	for _, part := range parts {
		part = trimBlankLines(part)
		if len(part) == 0 {
			continue
		}
		if len(out) > 0 {
			out = append(out, "")
		}
		out = append(out, part...)
	}
	return []byte(strings.Join(out, "\n") + "\n"), changed, nil
}

// addedLines returns the lines marked added, keeping a blank line between
// two of them wherever local had one.
func addedLines(lines []string, added []bool) []string {
	var out []string
	blankSince := false
	for i, line := range lines {
		switch {
		case added[i]:
			if blankSince && len(out) > 0 {
				out = append(out, "")
			}
			out = append(out, line)
			blankSince = false
		case strings.TrimSpace(line) == "":
			blankSince = true
		}
	}
	return out
}

func trimBlankLines(lines []string) []string {
	for len(lines) > 0 && strings.TrimSpace(lines[0]) == "" {
		lines = lines[1:]
	}
	for len(lines) > 0 && strings.TrimSpace(lines[len(lines)-1]) == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}
