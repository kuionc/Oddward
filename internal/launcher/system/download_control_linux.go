// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package system

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime/metrics"
	"strconv"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"
)

func samplePatchPressure() patchPressure {
	s := patchPressure{}
	if data, err := os.ReadFile("/proc/meminfo"); err == nil {
		values := map[string]uint64{}
		for _, line := range strings.Split(string(data), "\n") {
			fields := strings.Fields(line)
			if len(fields) < 2 {
				continue
			}
			n, err := strconv.ParseUint(fields[1], 10, 64)
			if err != nil {
				continue
			}
			values[strings.TrimSuffix(fields[0], ":")] = n << 10
		}
		s.total = values["MemTotal"]
		s.available = values["MemAvailable"]
		limit, committed := values["CommitLimit"], values["Committed_AS"]
		if limit > committed {
			s.commit = limit - committed
		}
		if s.commit == 0 {
			s.commit = s.available
		}
	}
	if f, err := os.Open("/proc/stat"); err == nil {
		sc := bufio.NewScanner(f)
		if sc.Scan() {
			fields := strings.Fields(sc.Text())
			if len(fields) >= 5 && fields[0] == "cpu" {
				var total, idle uint64
				for i, raw := range fields[1:] {
					n, err := strconv.ParseUint(raw, 10, 64)
					if err != nil {
						continue
					}
					total += n
					if i == 3 || i == 4 {
						idle += n
					}
				}
				s.cpu, s.idle = total, idle
			}
		}
		f.Close()
	}
	if data, err := os.ReadFile("/proc/self/stat"); err == nil {
		if i := strings.LastIndexByte(string(data), ')'); i >= 0 {
			fields := strings.Fields(string(data)[i+1:])
			parse := func(idx int) uint64 {
				if idx < 0 || idx >= len(fields) {
					return 0
				}
				n, _ := strconv.ParseUint(fields[idx], 10, 64)
				return n
			}
			s.faults = parse(7) + parse(9)
			s.processCPU = parse(11) + parse(12)
		}
	}
	if data, err := os.ReadFile("/proc/self/status"); err == nil {
		for _, line := range strings.Split(string(data), "\n") {
			fields := strings.Fields(line)
			if len(fields) < 2 {
				continue
			}
			n, err := strconv.ParseUint(fields[1], 10, 64)
			if err != nil || len(fields) < 3 || fields[2] != "kB" {
				continue
			}
			switch strings.TrimSuffix(fields[0], ":") {
			case "VmRSS":
				s.rss = n << 10
			case "RssAnon":
				s.private = n << 10
			}
		}
	}
	if s.private == 0 {
		s.private = s.rss
	}
	s.battery = linuxBatteryDischarging()
	counters := [...]metrics.Sample{
		{Name: "/gc/heap/live:bytes"},
		{Name: "/gc/heap/allocs:bytes"},
		{Name: "/gc/cycles/total:gc-cycles"},
	}
	metrics.Read(counters[:])
	s.heap, s.allocated, s.cycles = counters[0].Value.Uint64(), counters[1].Value.Uint64(), counters[2].Value.Uint64()
	return s
}

func linuxBatteryDischarging() bool {
	entries, err := os.ReadDir("/sys/class/power_supply")
	if err != nil {
		return true
	}
	for _, entry := range entries {
		dir := filepath.Join("/sys/class/power_supply", entry.Name())
		kind, err := os.ReadFile(filepath.Join(dir, "type"))
		if err != nil || strings.TrimSpace(string(kind)) != "Battery" {
			continue
		}
		status, err := os.ReadFile(filepath.Join(dir, "status"))
		if err != nil {
			return true
		}
		switch strings.TrimSpace(string(status)) {
		case "Discharging", "Not charging":
			return true
		}
	}
	return false
}

func patchStorageClass(root string) patchStorage {
	st, err := statPathDevice(root)
	if err != nil {
		return patchConservative
	}
	major, minor := unix.Major(uint64(st.Dev)), unix.Minor(uint64(st.Dev))
	link := fmt.Sprintf("/sys/dev/block/%d:%d", major, minor)
	rotational, err := os.ReadFile(filepath.Join(link, "queue", "rotational"))
	if err != nil || strings.TrimSpace(string(rotational)) != "0" {
		return patchConservative
	}
	target, err := filepath.EvalSymlinks(link)
	if err != nil {
		return patchSolidState
	}
	if strings.Contains(filepath.Base(target), "nvme") {
		return patchNVMe
	}
	return patchSolidState
}

func patchVolumeRelation(source, work string) string {
	a, okA := linuxPhysicalDisk(source)
	b, okB := linuxPhysicalDisk(work)
	if !okA || !okB {
		return "unknown"
	}
	if a == b {
		return "shared"
	}
	return "independent"
}

func statPathDevice(path string) (syscall.Stat_t, error) {
	current := filepath.Clean(path)
	for {
		var st syscall.Stat_t
		err := syscall.Stat(current, &st)
		if err == nil {
			return st, nil
		}
		if !errors.Is(err, syscall.ENOENT) && !errors.Is(err, syscall.ENOTDIR) {
			return syscall.Stat_t{}, err
		}
		parent := filepath.Dir(current)
		if parent == current {
			return syscall.Stat_t{}, err
		}
		current = parent
	}
}

func linuxPhysicalDisk(path string) (string, bool) {
	st, err := statPathDevice(path)
	if err != nil {
		return "", false
	}
	devLink := fmt.Sprintf("/sys/dev/block/%d:%d", unix.Major(uint64(st.Dev)), unix.Minor(uint64(st.Dev)))
	target, err := filepath.EvalSymlinks(devLink)
	if err != nil {
		return "", false
	}
	base := filepath.Base(target)
	if filepath.Base(filepath.Dir(target)) == "block" {
		return base, true
	}
	return filepath.Base(filepath.Dir(target)), true
}
