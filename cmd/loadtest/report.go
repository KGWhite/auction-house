package main

import (
	"fmt"
	"maps"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// histogram has buckets that are 5 percent wide, from 0.1 ms.
type histogram struct {
	n [320]atomic.Int64
}

const (
	bucketMin  = float64(100 * time.Microsecond)
	bucketStep = 1.05
)

func (h *histogram) add(d time.Duration) {
	i := 0
	if float64(d) > bucketMin {
		i = min(len(h.n)-1, int(math.Log(float64(d)/bucketMin)/math.Log(bucketStep))+1)
	}
	h.n[i].Add(1)
}

func (h *histogram) quantile(q float64) time.Duration {
	var total, sum int64
	for i := range h.n {
		total += h.n[i].Load()
	}
	for i := range h.n {
		if sum += h.n[i].Load(); total > 0 && float64(sum) >= q*float64(total) {
			return time.Duration(bucketMin * math.Pow(bucketStep, float64(i)))
		}
	}
	return 0
}

func (h *histogram) String() string {
	ms := func(q float64) float64 { return float64(h.quantile(q)) / float64(time.Millisecond) }
	return fmt.Sprintf("p50 %.0f  p95 %.0f  p99 %.0f ms", ms(0.5), ms(0.95), ms(0.99))
}

type counter struct {
	mu sync.Mutex
	n  map[string]int
}

func (c *counter) add(what string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.n == nil {
		c.n = map[string]int{}
	}
	c.n[what]++
}

func (c *counter) String() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.n) == 0 {
		return "none"
	}
	var out []string
	for _, k := range slices.Sorted(maps.Keys(c.n)) {
		out = append(out, fmt.Sprintf("%s: %d", k, c.n[k]))
	}
	return strings.Join(out, ", ")
}

// gameProcesses are the command names of everything a player's request passes.
var gameProcesses = []string{"caddy", "docker-proxy", "nginx", "server", "postgres", "worker"}

// usage is what the machine has consumed up to one moment. CPU times are in
// clock ticks of 10 ms.
type usage struct {
	at               time.Time
	cpu              map[string]float64 // by process name
	mem              map[string]float64 // MB, shared memory counted once
	gameBusy, others float64            // by CPU, including the kernel's network processing
	gameN, otherN    int
}

func sample(gameCPUs string) usage {
	u := usage{at: time.Now(), cpu: map[string]float64{}, mem: map[string]float64{}}
	stats, _ := filepath.Glob("/proc/[0-9]*/stat")
	for _, path := range stats {
		b, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		s := string(b)
		open, end := strings.IndexByte(s, '('), strings.LastIndexByte(s, ')')
		name, f := s[open+1:end], strings.Fields(s[end+2:])
		if path == fmt.Sprintf("/proc/%d/stat", os.Getpid()) {
			name = "loadtest"
		} else if !slices.Contains(gameProcesses, name) {
			continue
		}
		u.cpu[name] += number(f[11]) + number(f[12])
		smaps, _ := os.ReadFile(filepath.Join(filepath.Dir(path), "smaps_rollup"))
		for line := range strings.Lines(string(smaps)) {
			if f := strings.Fields(line); f[0] == "Pss:" {
				u.mem[name] += number(f[1]) / 1024
			}
		}
	}
	b, _ := os.ReadFile("/proc/stat")
	game := strings.Split(gameCPUs, ",")
	for line := range strings.Lines(string(b)) {
		f := strings.Fields(line)
		id, ok := strings.CutPrefix(f[0], "cpu")
		if !ok || id == "" {
			continue
		}
		busy := number(f[1]) + number(f[2]) + number(f[3]) + number(f[6]) + number(f[7])
		if slices.Contains(game, id) {
			u.gameBusy += busy
			u.gameN++
		} else {
			u.others += busy
			u.otherN++
		}
	}
	return u
}

func number(s string) float64 {
	n, _ := strconv.ParseFloat(s, 64)
	return n
}

func printCPU(a, b usage) {
	ticks := b.at.Sub(a.at).Seconds() * 100
	fmt.Printf("  game CPUs %.0f%% busy, load generator CPUs %.0f%% busy\n",
		100*(b.gameBusy-a.gameBusy)/ticks/float64(a.gameN), 100*(b.others-a.others)/ticks/float64(max(1, a.otherN)))
	fmt.Print("  cores / MB:")
	for _, name := range append(slices.Clone(gameProcesses), "loadtest") {
		fmt.Printf("  %s %.2f/%.0f", name, (b.cpu[name]-a.cpu[name])/ticks, b.mem[name])
	}
	fmt.Println()
}

func (r *run) report(a, b usage, online int64) {
	s := b.at.Sub(a.at).Seconds()
	per := func(n *atomic.Int64) float64 { return float64(n.Load()) / s }
	fmt.Printf("players %d, streams open %d (average)\n", r.o.players, online)
	fmt.Printf("  update  %s   (bid sent until another screen has the price)\n", &r.update)
	fmt.Printf("  list    %s\n  bid     %s\n  other   %s\n  connect %s\n", &r.list, &r.bid, &r.other, &r.connect)
	fmt.Printf("  per second: requests %.0f, bids accepted %.1f, too low %.1f, refused %.1f, events %.0f, received %.1f Mbit\n",
		per(&r.requests), per(&r.accepted), per(&r.tooLow), per(&r.refused), per(&r.events), per(&r.bytes)*8/1e6)
	fmt.Printf("  streams dropped %d, refused %d; failed: %s\n", r.dropped.Load(), r.noStream.Load(), &r.failed)
	printCPU(a, b)
	fmt.Printf("  load generator lag %s\n", &r.lag)
}
