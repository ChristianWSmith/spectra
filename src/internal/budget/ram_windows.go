//go:build windows

// SALVAGED VERBATIM from the axed evidence branch work/budgetmem
// (commit d840ea7b, 2026-12-06), re-adopted 2026-12-07 for the
// free-memory admission gate (owner: soft-resurrect the ONE part of
// budgetmem that was never disputed). Fail-off contract: a failed call
// answers ok = false and the gate opens — never stall on a probe bug.

package budget

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

// kernel32's GlobalMemoryStatusEx (the MEMORYSTATUSEX query; x/sys does
// not wrap it, so the proc is loaded from the system DLL directly).
var (
	kernel32                 = windows.NewLazySystemDLL("kernel32.dll")
	procGlobalMemoryStatusEx = kernel32.NewProc("GlobalMemoryStatusEx")
)

// memoryStatusEx is the MEMORYSTATUSEX layout (winbase.h): Length must
// be set to sizeof(struct) before the call; TotalPhys and AvailPhys
// are already in bytes (no unit multiply).
type memoryStatusEx struct {
	Length               uint32
	MemoryLoad           uint32
	TotalPhys            uint64
	AvailPhys            uint64
	TotalPageFile        uint64
	AvailPageFile        uint64
	TotalVirtual         uint64
	AvailVirtual         uint64
	AvailExtendedVirtual uint64
}

// platformAvailableRAM reports AvailPhys — physical memory available
// without swapping, Windows' counterpart of Linux's MemAvailable — and
// whether the query succeeded. A failed call answers ok=false — the
// gate then fails OFF (see fitsLocked), never stalls on a probe bug.
// (The proc's last-error value is meaningless for this API: it reports
// success through the return code alone, which is what r checks.)
func platformAvailableRAM() (int64, bool) {
	var m memoryStatusEx
	m.Length = uint32(unsafe.Sizeof(m))
	r, _, _ := procGlobalMemoryStatusEx.Call(uintptr(unsafe.Pointer(&m)))
	if r == 0 {
		return 0, false
	}
	return int64(m.AvailPhys), true
}
