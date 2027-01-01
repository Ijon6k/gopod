package podman

import (
	"bufio"
	"os"
	"strconv"
	"strings"
	"sync"
)

type cpuSample struct {
	total uint64
	idle  uint64
}

var (
	hostCPUMu   sync.Mutex
	hostCPUPREV cpuSample
	hostCPUInit bool
)

func readCPUSample() (cpuSample, bool) {
	f, err := os.Open("/proc/stat")
	if err != nil {
		return cpuSample{}, false
	}
	defer f.Close()

	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := sc.Text()
		if !strings.HasPrefix(line, "cpu ") {
			continue
		}
		fields := strings.Fields(line)[1:]
		if len(fields) < 4 {
			return cpuSample{}, false
		}
		var vals [8]uint64
		for i := 0; i < len(fields) && i < len(vals); i++ {
			v, err := strconv.ParseUint(fields[i], 10, 64)
			if err != nil {
				return cpuSample{}, false
			}
			vals[i] = v
		}
		var total uint64
		for _, v := range vals {
			total += v
		}
		// user, nice, system, idle, iowait, irq, softirq, steal.
		// guest/guest_nice are already included in user/nice on Linux.
		idle := vals[3] + vals[4]
		return cpuSample{total: total, idle: idle}, true
	}
	return cpuSample{}, false
}

func cpuPercentFromSamples(prev, cur cpuSample) (float64, bool) {
	if cur.total <= prev.total {
		return 0, false
	}
	totalDelta := cur.total - prev.total
	idleDelta := uint64(0)
	if cur.idle > prev.idle {
		idleDelta = cur.idle - prev.idle
	}
	if idleDelta > totalDelta {
		idleDelta = totalDelta
	}
	pct := 100 * float64(totalDelta-idleDelta) / float64(totalDelta)
	if pct < 0 {
		pct = 0
	}
	if pct > 100 {
		pct = 100
	}
	return pct, true
}

func primeHostCPUSampler() {
	sample, ok := readCPUSample()
	if !ok {
		return
	}
	hostCPUMu.Lock()
	hostCPUPREV = sample
	hostCPUInit = true
	hostCPUMu.Unlock()
}

// hostCPUPercent returns realtime host CPU utilization from /proc/stat deltas.
// ok is false until two samples are available.
func hostCPUPercent() (float64, bool) {
	cur, ok := readCPUSample()
	if !ok {
		return 0, false
	}
	hostCPUMu.Lock()
	defer hostCPUMu.Unlock()
	if !hostCPUInit {
		hostCPUPREV = cur
		hostCPUInit = true
		return 0, false
	}
	pct, valid := cpuPercentFromSamples(hostCPUPREV, cur)
	hostCPUPREV = cur
	return pct, valid
}
