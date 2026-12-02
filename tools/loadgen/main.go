package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"sort"
	"sync"
	"time"
)

type workerResult struct {
	latencies []time.Duration
	statuses  map[int]int
	errors    int
	non2xx    int
}

func main() {
	url := flag.String("url", "http://localhost:8080/api/users", "target URL")
	concurrency := flag.Int("c", 500, "number of concurrent connections")
	duration := flag.Duration("d", 10*time.Second, "test duration")
	timeout := flag.Duration("timeout", 10*time.Second, "per-request timeout")
	flag.Parse()

	if *concurrency < 1 || *duration <= 0 {
		fmt.Fprintln(os.Stderr, "concurrency and duration must be positive")
		os.Exit(2)
	}

	transport := &http.Transport{
		MaxIdleConns:        *concurrency * 2,
		MaxIdleConnsPerHost: *concurrency,
		MaxConnsPerHost:     *concurrency,
		IdleConnTimeout:     90 * time.Second,
		DisableCompression:  true,
	}
	client := &http.Client{
		Transport: transport,
		Timeout:   *timeout,
	}
	defer transport.CloseIdleConnections()

	ctx, cancel := context.WithTimeout(context.Background(), *duration)
	defer cancel()

	results := make([]workerResult, *concurrency)
	var wg sync.WaitGroup
	wg.Add(*concurrency)

	start := time.Now()
	for i := 0; i < *concurrency; i++ {
		go func(i int) {
			defer wg.Done()
			results[i] = workerResult{statuses: make(map[int]int)}
			for ctx.Err() == nil {
				req, err := http.NewRequestWithContext(ctx, http.MethodGet, *url, nil)
				if err != nil {
					results[i].errors++
					return
				}

				requestStart := time.Now()
				resp, err := client.Do(req)
				latency := time.Since(requestStart)
				if err != nil {
					if ctx.Err() == nil {
						results[i].errors++
					}
					continue
				}
				_, readErr := io.Copy(io.Discard, resp.Body)
				_ = resp.Body.Close()
				if ctx.Err() != nil || readErr != nil {
					continue
				}

				results[i].latencies = append(results[i].latencies, latency)
				results[i].statuses[resp.StatusCode]++
				if resp.StatusCode < 200 || resp.StatusCode >= 400 {
					results[i].non2xx++
				}
			}
		}(i)
	}
	wg.Wait()
	elapsed := time.Since(start)

	var all []time.Duration
	statuses := make(map[int]int)
	errors, non2xx := 0, 0
	for _, result := range results {
		all = append(all, result.latencies...)
		for status, count := range result.statuses {
			statuses[status] += count
		}
		errors += result.errors
		non2xx += result.non2xx
	}

	if len(all) == 0 {
		fmt.Println("no successful requests")
		os.Exit(1)
	}

	sort.Slice(all, func(i, j int) bool { return all[i] < all[j] })
	var total time.Duration
	for _, latency := range all {
		total += latency
	}

	fmt.Printf("URL:         %s\n", *url)
	fmt.Printf("Concurrency: %d\n", *concurrency)
	fmt.Printf("Duration:    %.2fs\n", elapsed.Seconds())
	fmt.Printf("Requests:    %d\n", len(all))
	fmt.Printf("RPS:         %.0f\n", float64(len(all))/elapsed.Seconds())
	fmt.Printf("Latency:     avg=%s p50=%s p90=%s p99=%s max=%s\n",
		(total / time.Duration(len(all))).Round(time.Microsecond),
		percentile(all, 50).Round(time.Microsecond),
		percentile(all, 90).Round(time.Microsecond),
		percentile(all, 99).Round(time.Microsecond),
		all[len(all)-1].Round(time.Microsecond),
	)
	fmt.Printf("Statuses:    %v\n", statuses)
	fmt.Printf("Errors:      %d\n", errors)
	fmt.Printf("Non-2xx:     %d\n", non2xx)
}

func percentile(sorted []time.Duration, p int) time.Duration {
	if len(sorted) == 0 {
		return 0
	}
	index := (p * len(sorted)) / 100
	if index >= len(sorted) {
		index = len(sorted) - 1
	}
	return sorted[index]
}
