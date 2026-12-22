package update

import "strings"

// deriveImageTag rebuilds a base image tag by replacing its leading version
// with newVersion while preserving the tag suffix. It returns "" when the image
// name does not contain imageSubstr or the tag has no version prefix.
func deriveImageTag(current, imageSubstr, newVersion string) string {
	parts := strings.SplitN(current, ":", 2)
	if len(parts) != 2 {
		return ""
	}

	image := parts[0]
	if !strings.Contains(image, imageSubstr) {
		return ""
	}

	tag := parts[1]
	i := 0
	for i < len(tag) && (tag[i] >= '0' && tag[i] <= '9' || tag[i] == '.') {
		i++
	}
	if i == 0 {
		return ""
	}

	return image + ":" + newVersion + tag[i:]
}

// fromImage extracts the "image:tag" from a FROM line, or "" when the line is
// not a FROM instruction.
func fromImage(line string) string {
	fields := strings.Fields(strings.TrimSpace(line))
	if len(fields) < 2 || fields[0] != "FROM" {
		return ""
	}
	for _, f := range fields[1:] {
		if strings.HasPrefix(f, "--") {
			continue
		}
		return f
	}
	return ""
}

// setDockerImageVersions rewrites every FROM image whose name contains
// imageSubstr to newVersion, returning the new content and whether it changed.
func setDockerImageVersions(dockerfile, imageSubstr, newVersion string) (string, bool) {
	lines := strings.Split(dockerfile, "\n")
	changed := false
	for i, line := range lines {
		img := fromImage(line)
		if img == "" || !strings.Contains(img, imageSubstr) {
			continue
		}
		derived := deriveImageTag(img, imageSubstr, newVersion)
		if derived == "" || derived == img {
			continue
		}
		lines[i] = strings.Replace(line, img, derived, 1)
		changed = true
	}
	return strings.Join(lines, "\n"), changed
}

// resolveImageTag returns the best available tag for the target version,
// preferring one with the current suffix. It falls back to the exact version,
// then to the shortest tag that starts with "version-", and finally "".
func resolveImageTag(tags []string, version, suffix string) string {
	if version == "" {
		return ""
	}

	tagSet := make(map[string]bool, len(tags))
	for _, t := range tags {
		tagSet[t] = true
	}

	if suffix != "" && tagSet[version+suffix] {
		return version + suffix
	}
	if tagSet[version] {
		return version
	}

	prefix := version + "-"
	best := ""
	for _, t := range tags {
		if !strings.HasPrefix(t, prefix) {
			continue
		}
		if best == "" || len(t) < len(best) {
			best = t
		}
	}
	return best
}

// deriveImageTagResolved derives a valid image tag for newVersion, preserving
// the current suffix when it exists in the registry and falling back to the
// closest valid tag (or the naive derivation when the registry is unavailable).
func (s *UpdateService) deriveImageTagResolved(current, imageSubstr, newVersion string) string {
	image, tag, ok := splitImageRef(current)
	if !ok || !strings.Contains(image, imageSubstr) {
		return ""
	}

	_, suffix := splitTag(tag)

	tags, err := s.fetchImageTags(image)
	if err != nil || len(tags) == 0 {
		return deriveImageTag(current, imageSubstr, newVersion)
	}

	if resolved := resolveImageTag(tags, newVersion, suffix); resolved != "" {
		return image + ":" + resolved
	}
	return deriveImageTag(current, imageSubstr, newVersion)
}

// fetchImageTags returns the tags available for an image, consulting Docker Hub
// (with a GHCR fallback for non-Docker-Hub images).
func (s *UpdateService) fetchImageTags(image string) ([]string, error) {
	return dockerHubTags(s.httpClient, image)
}

// splitTag splits a Docker image tag into its leading version (digits and dots)
// and the remaining suffix.
func splitTag(tag string) (version, suffix string) {
	i := 0
	for i < len(tag) && (tag[i] >= '0' && tag[i] <= '9' || tag[i] == '.') {
		i++
	}
	return tag[:i], tag[i:]
}

// splitImageRef splits "image:tag" into name and tag. It returns ok=false when
// the ref has no tag.
func splitImageRef(ref string) (name, tag string, ok bool) {
	parts := strings.SplitN(ref, ":", 2)
	if len(parts) != 2 || parts[0] == "" {
		return "", "", false
	}
	return parts[0], parts[1], true
}

// matchDockerImage returns the current "image:tag" in the Dockerfile that
// matches the target ref (same image name and same tag suffix), or "".
func matchDockerImage(dockerfile, targetRef string) string {
	name, targetTag, ok := splitImageRef(targetRef)
	if !ok {
		return ""
	}
	_, targetSuffix := splitTag(targetTag)

	for _, line := range strings.Split(dockerfile, "\n") {
		img := fromImage(line)
		if img == "" {
			continue
		}
		imgName, imgTag, ok := splitImageRef(img)
		if !ok || imgName != name {
			continue
		}
		_, suffix := splitTag(imgTag)
		if suffix == targetSuffix {
			return img
		}
	}
	return ""
}

// setDockerImageTags rewrites every Dockerfile image matching the target ref
// (same name and tag suffix) to the target tag. It returns the new content and
// how many FROM lines changed.
func setDockerImageTags(dockerfile string, targetRefs []string) (string, int) {
	lines := strings.Split(dockerfile, "\n")
	changed := 0

	for _, ref := range targetRefs {
		name, targetTag, ok := splitImageRef(ref)
		if !ok {
			continue
		}
		_, targetSuffix := splitTag(targetTag)
		for i, line := range lines {
			img := fromImage(line)
			if img == "" {
				continue
			}
			imgName, imgTag, ok := splitImageRef(img)
			if !ok || imgName != name {
				continue
			}
			_, suffix := splitTag(imgTag)
			if suffix != targetSuffix {
				continue
			}
			replacement := name + ":" + targetTag
			if img != replacement {
				lines[i] = strings.Replace(line, img, replacement, 1)
				changed++
			}
		}
	}

	return strings.Join(lines, "\n"), changed
}

// findDockerImageVersion returns the version prefix of the first FROM image
// whose name contains imageSubstr, or "".
func findDockerImageVersion(dockerfile, imageSubstr string) string {
	for _, line := range strings.Split(dockerfile, "\n") {
		img := fromImage(line)
		if img == "" || !strings.Contains(img, imageSubstr) {
			continue
		}
		parts := strings.SplitN(img, ":", 2)
		if len(parts) != 2 {
			continue
		}
		tag := parts[1]
		i := 0
		for i < len(tag) && (tag[i] >= '0' && tag[i] <= '9' || tag[i] == '.') {
			i++
		}
		if i > 0 {
			return tag[:i]
		}
	}
	return ""
}
