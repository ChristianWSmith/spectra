//go:build linux

// SALVAGED VERBATIM from the axed evidence branch work/budgetmem
// (commit d840ea7b, 2026-12-06), re-adopted 2026-12-07 for the
// free-memory admission gate (owner: soft-resurrect the ONE part of
// budgetmem that was never disputed — the platform query plus the
// admission at job start). The fail-off contract in this file (any read
// or parse failure answers ok = false, so the gate never stalls on a
// probe bug) is load-bearing: do not "fix" it into a guess.

package budget

import (
	"bufio"
	"os"
	"strconv"
	"strings"
)

// platformAvailableRAM reports MemAvailable (bytes) and whether the
// query succeeded. MemAvailable is the kernel's estimate of memory a
// new workload can take without swapping — reclaimable page cache
// COUNTS, unlike MemFree (the owner's instruction, 2026-12-06:
// "not MemFree — reclaimable cache counts"). sysinfo(2) only exposes
// Freeram (= MemFree), so the figure comes from /proc/meminfo. Any
// read/parse failure answers ok=false — the gate then fails OFF (see
// fitsLocked), never stalls on a probe bug.
func platformAvailableRAM() (int64, bool) {
	f, err := os.Open("/proc/meminfo")
	if err != nil {
		return 0, false
	}
	defer func() { _ = f.Close() }()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := sc.Text()
		if !strings.HasPrefix(line, "MemAvailable:") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			return 0, false
		}
		kb, err := strconv.ParseInt(fields[1], 10, 64)
		if err != nil || kb < 0 {
			return 0, false
		}
		return kb * 1024, true
	}
	return 0, false
}
