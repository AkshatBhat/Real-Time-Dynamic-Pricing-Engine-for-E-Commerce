// Command api-loadtest simulates many concurrent users calling one API URL and
// prints latency percentiles (see SETUP.md, "Load testing").
//
//	go run ./backend/cmd/api-loadtest -c 1000 -d 30s -think 1s
package main

import (
	"flag"
	"fmt"
	"io"
	"net/http"
	"sort"
	"sync"
	"time"
)

func main() {
	url := flag.String("url", "http://localhost:8080/price/PA", "URL to request")
	users := flag.Int("c", 1000, "concurrent simulated users")
	dur := flag.Duration("d", 30*time.Second, "test duration")
	think := flag.Duration("think", 0, "pause per user between requests (0 = nonstop)")
	flag.Parse()

	transport := &http.Transport{MaxIdleConns: *users, MaxIdleConnsPerHost: *users, MaxConnsPerHost: *users}
	client := &http.Client{Transport: transport, Timeout: 5 * time.Second}

	var (
		mu        sync.Mutex
		latencies []time.Duration
		errors    int
		wg        sync.WaitGroup
	)
	deadline := time.Now().Add(*dur)
	for i := 0; i < *users; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			local := make([]time.Duration, 0, 4096)
			localErrors := 0
			for time.Now().Before(deadline) {
				start := time.Now()
				resp, err := client.Get(*url)
				if err != nil {
					localErrors++
					continue
				}
				_, _ = io.Copy(io.Discard, resp.Body)
				resp.Body.Close()
				if resp.StatusCode != http.StatusOK {
					localErrors++
					continue
				}
				local = append(local, time.Since(start))
				time.Sleep(*think)
			}
			mu.Lock()
			latencies = append(latencies, local...)
			errors += localErrors
			mu.Unlock()
		}()
	}
	wg.Wait()

	sort.Slice(latencies, func(i, j int) bool { return latencies[i] < latencies[j] })
	pct := func(q float64) time.Duration {
		if len(latencies) == 0 {
			return 0
		}
		return latencies[int(float64(len(latencies)-1)*q)]
	}
	fmt.Printf("users=%d duration=%s think=%s ok=%d errors=%d rps=%.0f p50=%s p95=%s p99=%s max=%s\n",
		*users, *dur, *think, len(latencies), errors, float64(len(latencies))/dur.Seconds(),
		pct(0.50), pct(0.95), pct(0.99), pct(1.0))
}
