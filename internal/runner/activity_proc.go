package runner

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

const (
	// cpuSampleInterval is how often /proc is read while a tool call runs.
	cpuSampleInterval = 10 * time.Second
	// cpuNoticeable is the CPU time in one sample that counts as progress:
	// the pilot's 3 seconds in 5 minutes, for one interval.
	cpuNoticeable = aiv1.OverdueIdleCPUSeconds * time.Second / (aiv1.ActivityCPUWindow / cpuSampleInterval)
	// clockTick is the unit of the times in /proc/<pid>/stat (USER_HZ, 100
	// on every Linux platform Go supports).
	clockTick = time.Second / 100
)

// cpuSample is the CPU time used up to a moment.
type cpuSample struct {
	at   time.Time
	used time.Duration
}

// cpuMeter adds up the CPU time of the container's processes. used grows with
// every rise of their sum and never falls: a process that ends takes its time
// along unless its parent waited for it.
type cpuMeter struct {
	sum, used time.Duration
	samples   []cpuSample // at most aiv1.ActivityCPUWindow old, and one older
}

// add takes the sum measured at now and returns how much it rose.
func (m *cpuMeter) add(now time.Time, sum time.Duration) time.Duration {
	rise := time.Duration(0)
	if len(m.samples) > 0 {
		rise = max(sum-m.sum, 0)
	}
	m.sum, m.used = sum, m.used+rise
	m.samples = append(m.samples, cpuSample{now, m.used})
	for len(m.samples) > 1 && !m.samples[1].at.After(now.Add(-aiv1.ActivityCPUWindow)) {
		m.samples = m.samples[1:]
	}
	return rise
}

// since is the CPU time used after from; ok is false without a sample.
func (m *cpuMeter) since(from time.Time) (d time.Duration, ok bool) {
	if len(m.samples) == 0 {
		return 0, false
	}
	base := m.samples[0].used
	for _, s := range m.samples {
		if s.at.After(from) {
			break
		}
		base = s.used
	}
	return m.used - base, true
}

// cli names the process of the engine's CLI, whose CPU time does not count.
func (e *engineTools) cli(p *os.Process) {
	if e != nil && p != nil {
		e.t.mu.Lock()
		e.cliPID = p.Pid
		e.t.mu.Unlock()
	}
}

// watch samples the CPU time until ctx is done.
func (t *toolTracker) watch(ctx context.Context) {
	tick := time.NewTicker(cpuSampleInterval)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			t.mu.Lock()
			t.sample()
			t.mu.Unlock()
		}
	}
}

// sample measures the CPU time while a tool call runs. t.mu is held.
func (t *toolTracker) sample() {
	if len(t.calls) == 0 {
		return
	}
	self := t.selfPID
	if self == 0 {
		self = os.Getpid()
	}
	var clis []int
	for _, e := range t.engines {
		if e.cliPID == 0 {
			return // it would count as a command
		}
		clis = append(clis, e.cliPID)
	}
	now := t.clock()
	if sum, ok := cpuTime(orDefault(t.proc, "/proc"), self, clis); ok && t.cpu.add(now, sum) >= cpuNoticeable {
		t.progress = now
	}
}

// cpuTime sums the CPU time of every process under root and of the children
// they waited for: a build of many short compiler processes would look idle
// without them. The agent server (self) and the engines' CLIs are left out,
// with cursor's "worker-server", a second process of its CLI. ok is false
// without /proc.
func cpuTime(root string, self int, clis []int) (sum time.Duration, ok bool) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return 0, false
	}
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil || pid == self || slices.Contains(clis, pid) {
			continue
		}
		stat, err := os.ReadFile(filepath.Join(root, e.Name(), "stat"))
		if err != nil {
			continue // it ended meanwhile
		}
		// The command name in parentheses may hold anything, also ")".
		f := strings.Fields(string(stat[strings.LastIndexByte(string(stat), ')')+1:]))
		if len(f) < 15 {
			continue
		}
		if ppid, _ := strconv.Atoi(f[1]); slices.Contains(clis, ppid) && isWorkerServer(filepath.Join(root, e.Name(), "cmdline")) {
			continue
		}
		for _, ticks := range f[11:15] { // utime, stime, cutime, cstime
			n, _ := strconv.ParseInt(ticks, 10, 64)
			sum += time.Duration(n) * clockTick
		}
	}
	return sum, true
}

func isWorkerServer(cmdline string) bool {
	b, _ := os.ReadFile(cmdline) // #nosec G304 -- a file of /proc; only tests set another root
	return slices.Contains(strings.Split(string(b), "\x00"), "worker-server")
}

// memory is what the container uses of its memory limit (cgroup v2); 0 for
// what is not known, a limit of "max" is none.
func memory(root string) (used, limit int64) {
	read := func(name string) int64 {
		b, _ := os.ReadFile(filepath.Join(root, name)) // #nosec G304 -- a file of the cgroup; only tests set another root
		n, _ := strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64)
		return n
	}
	return read("memory.current"), read("memory.max")
}
