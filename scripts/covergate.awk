# Reads `go test -cover` output and fails when a package listed in `gated`
# (one import path per line) is below `min` percent or missing from the output.
/coverage: |\[no test files\]/ {
	pkg = ""
	for (i = 1; i <= NF; i++) {
		if ($i ~ /^github\.com\//) pkg = $i
		if ($i == "coverage:") pct[pkg] = $(i + 1)
	}
	seen[pkg] = 1
}
END {
	count = split(gated, want, "\n")
	for (i = 1; i <= count; i++) {
		pkg = want[i]
		if (!(pkg in seen)) {
			printf "coverage: no result for %s\n", pkg
			bad = 1
			continue
		}
		# Packages without statements print no percentage.
		if (!(pkg in pct) || pct[pkg] == "[no") continue
		value = pct[pkg]
		sub(/%$/, "", value)
		if (value + 0 < min) {
			printf "coverage: %s has %s%%, minimum %s%%\n", pkg, value, min
			bad = 1
		}
	}
	if (!count) bad = 1
	if (!bad) printf "coverage: all %d gated packages are at or above %s%%\n", count, min
	exit bad
}
