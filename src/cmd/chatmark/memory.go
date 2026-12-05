package main

import (
	"log"
	"os"
	"runtime"
	"runtime/pprof"
	"time"
)

// Memory diagnostics are opt-in and do not expose an HTTP endpoint.
func memoryDiagnostics(interval time.Duration, profile string) func() {
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		if interval <= 0 {
			return
		}
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
				var stats runtime.MemStats
				runtime.ReadMemStats(&stats)
				log.Printf("memory: heap_alloc=%d heap_inuse=%d heap_sys=%d sys=%d total_alloc=%d gc=%d", stats.HeapAlloc, stats.HeapInuse, stats.HeapSys, stats.Sys, stats.TotalAlloc, stats.NumGC)
			}
		}
	}()
	return func() {
		close(stop)
		<-done
		if profile == "" {
			return
		}
		file, err := os.OpenFile(profile, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0600)
		if err != nil {
			log.Printf("Heap profile: %v", err)
			return
		}
		runtime.GC()
		err = pprof.WriteHeapProfile(file)
		closeErr := file.Close()
		if err != nil {
			log.Printf("Heap profile: %v", err)
		}
		if closeErr != nil {
			log.Printf("Heap profile: %v", closeErr)
		}
	}
}
