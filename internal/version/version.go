package version

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

var (
	semverRe = regexp.MustCompile(`^(\d+)\.(\d+)\.(\d+)(?:-([0-9A-Za-z.-]+))?$`)
	preidRe  = regexp.MustCompile(`^[0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*$`)
)

// Version is a semantic version with optional prerelease identifier and number.
type Version struct {
	Major  int
	Minor  int
	Patch  int
	PreID  string
	PreNum int
	HasPre bool
}

func (v Version) String() string {
	base := fmt.Sprintf("%d.%d.%d", v.Major, v.Minor, v.Patch)
	if v.HasPre {
		return fmt.Sprintf("%s-%s.%d", base, v.PreID, v.PreNum)
	}
	return base
}

// Parse accepts "major.minor.patch" or "major.minor.patch-<preid>.<n>".
// Build metadata (+build) is intentionally not supported.
func Parse(s string) (Version, error) {
	m := semverRe.FindStringSubmatch(s)
	if m == nil {
		return Version{}, fmt.Errorf("invalid semantic version %q", s)
	}
	var v Version
	var err error
	if v.Major, err = strconv.Atoi(m[1]); err != nil {
		return Version{}, fmt.Errorf("invalid major version in %q: %w", s, err)
	}
	if v.Minor, err = strconv.Atoi(m[2]); err != nil {
		return Version{}, fmt.Errorf("invalid minor version in %q: %w", s, err)
	}
	if v.Patch, err = strconv.Atoi(m[3]); err != nil {
		return Version{}, fmt.Errorf("invalid patch version in %q: %w", s, err)
	}
	if m[4] != "" {
		v.HasPre = true
		if idx := strings.LastIndex(m[4], "."); idx > 0 {
			n, err := strconv.Atoi(m[4][idx+1:])
			if err != nil {
				return Version{}, fmt.Errorf("invalid prerelease number in %q", s)
			}
			v.PreID, v.PreNum = m[4][:idx], n
		} else {
			v.PreID = m[4]
		}
		if !preidRe.MatchString(v.PreID) {
			return Version{}, fmt.Errorf("invalid prerelease identifier %q", v.PreID)
		}
	}
	return v, nil
}

// Next computes the next version.
//
// level is "", "patch", "minor" or "major":
//   - An explicit level always increments that component, resets lower ones,
//     and starts the prerelease number at 0 when preid is given.
//   - With no level and no preid, a stable version gets patch +1 while a
//     prerelease version exits prerelease without further increment.
//   - With no level and a preid, a stable version gets patch +1 and enters
//     prerelease; an existing prerelease keeps its base version, incrementing
//     the number for the same preid or resetting it to 0 for a new preid.
func Next(cur Version, level, preid string) (Version, error) {
	switch level {
	case "", "patch", "minor", "major":
	default:
		return Version{}, fmt.Errorf("invalid release level %q (want patch, minor, or major)", level)
	}
	if preid != "" && !preidRe.MatchString(preid) {
		return Version{}, fmt.Errorf("invalid preid %q", preid)
	}

	next := cur
	if level != "" {
		switch level {
		case "major":
			next.Major++
			next.Minor, next.Patch = 0, 0
		case "minor":
			next.Minor++
			next.Patch = 0
		case "patch":
			next.Patch++
		}
		next.HasPre = preid != ""
		next.PreID = preid
		next.PreNum = 0
		return next, nil
	}

	if preid == "" {
		if cur.HasPre {
			next.HasPre = false
			next.PreID, next.PreNum = "", 0
		} else {
			next.Patch++
		}
		return next, nil
	}

	if cur.HasPre {
		if cur.PreID == preid {
			next.PreNum++
		} else {
			next.PreID = preid
			next.PreNum = 0
		}
	} else {
		next.Patch++
		next.HasPre = true
		next.PreID = preid
		next.PreNum = 0
	}
	return next, nil
}

// Current extracts the top-level "version" string field from a package.json document.
func Current(content string) (Version, error) {
	_, _, value, err := locateVersion([]byte(content))
	if err != nil {
		return Version{}, err
	}
	return Parse(value)
}

// ReplaceVersion replaces only the value of the top-level "version" string
// field, preserving key order, indentation and every other byte verbatim.
func ReplaceVersion(content, next string) (string, error) {
	start, end, value, err := locateVersion([]byte(content))
	if err != nil {
		return "", err
	}
	if _, err := Parse(value); err != nil {
		return "", err
	}
	quoted, err := json.Marshal(next)
	if err != nil {
		return "", err
	}
	return content[:start] + string(quoted) + content[end:], nil
}
