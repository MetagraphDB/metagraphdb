package utils

import (
	"bufio"
	"encoding/csv"
	"fmt"
	"os"
	"sync"
	"time"

	log "github.com/sirupsen/logrus"
)

type StatsWriter struct {
	writeErrors bool
	reportAsCsv bool
	mutex       *sync.Mutex
	headers     map[string]string
	metrics     map[string][]time.Duration
	errorLogs   map[string][]error

	txtWriter *bufio.Writer
	csvWriter *csv.Writer
	TotalRuns int
}

func NewStatsWriter(writeErrors bool, reportAsCsv bool, file *os.File) *StatsWriter {
	sw := &StatsWriter{
		writeErrors: writeErrors,
		reportAsCsv: reportAsCsv,

		mutex:     &sync.Mutex{},
		headers:   make(map[string]string),
		metrics:   make(map[string][]time.Duration),
		errorLogs: make(map[string][]error),
		TotalRuns: 0,
	}
	if sw.reportAsCsv {
		sw.csvWriter = csv.NewWriter(file)
		sw.setCsvSchema()
	} else {
		bufWriter := bufio.NewWriter(file)
		sw.txtWriter = bufWriter
	}
	return sw
}

func (sw *StatsWriter) WriteHeader(key, value string) {
	sw.headers[key] = value
}

func (sw *StatsWriter) WriteError(key string, err error) {
	if sw.writeErrors {
		sw.mutex.Lock()
		defer sw.mutex.Unlock()

		sw.errorLogs[key] = append(sw.errorLogs[key], err)
	}
}

func (sw *StatsWriter) WriteTime(key string, duration time.Duration) {
	sw.mutex.Lock()
	defer sw.mutex.Unlock()

	sw.metrics[key] = append(sw.metrics[key], duration)
}

func (sw *StatsWriter) Report() {
	sw.TotalRuns++

	if sw.reportAsCsv {
		sw.reportToCsv()
	} else {
		sw.reportToTxt()
	}
}

func (sw *StatsWriter) reportToTxt() {
	log.Info("Generating report...")
	sw.mutex.Lock()
	defer sw.mutex.Unlock()

	sw.txtWriter.WriteString("################# BEGIN REPORT #################\n")

	sw.txtWriter.WriteString("EXPERIMENT SPECS:\n")
	for key, value := range sw.headers {
		sw.txtWriter.WriteString(fmt.Sprintf("%s: %s\n", key, value))
	}

	sw.txtWriter.WriteString("\n")
	sw.txtWriter.WriteString("METRICS:\n")

	for key, durations := range sw.metrics {
		totalDuration := time.Duration(0)
		maxDuration := time.Duration(0)
		minDuration := time.Duration(0)
		for _, duration := range durations {
			totalDuration += duration
			if maxDuration == 0 || maxDuration < duration {
				maxDuration = duration
			}
			if minDuration == 0 || minDuration > duration {
				minDuration = duration
			}
		}
		averageDuration := totalDuration / time.Duration(len(durations))

		sw.txtWriter.WriteString(fmt.Sprintf("%s:\n", key))
		sw.txtWriter.WriteString(fmt.Sprintf("\tmax: %s\n", maxDuration))
		sw.txtWriter.WriteString(fmt.Sprintf("\tmin: %s\n", minDuration))
		sw.txtWriter.WriteString(fmt.Sprintf("\tavg: %s\n", averageDuration))
		sw.txtWriter.WriteString(fmt.Sprintf("\ttotal: %s\n", totalDuration))
		sw.txtWriter.WriteString("\n")
	}

	if sw.writeErrors {
		sw.txtWriter.WriteString("\n")
		sw.txtWriter.WriteString("ERRORS:\n")

		for key, errors := range sw.errorLogs {
			sw.txtWriter.WriteString(fmt.Sprintf("%s:\n", key))
			for _, err := range errors {
				sw.txtWriter.WriteString(fmt.Sprintf("\t- %v\n", err))
			}
			sw.txtWriter.WriteString("\n")
		}
	}

	sw.txtWriter.WriteString("################# END REPORT #################\n")
	sw.txtWriter.Flush()

	log.Info("Report generated")
}

/*
"N", "num_nodes", "num_metanodes",
"tree_num", "tree_depth",
"branch_factor", "test_workers",
"handle_node_min", "handle_node_max", "handle_node_avg", "handle_node_total",
"iterate_tree_min", "iterate_tree_max", "iterage_tree_avg", "iterate_tree_total",
"total_time"
*/
func (sw *StatsWriter) reportToCsv() {
	log.Info("Generating report...")
	sw.mutex.Lock()
	defer sw.mutex.Unlock()

	handleTimeMetrics := sw.metrics["handleNode"]
	iterateTreeMetrics := sw.metrics["iterateTree"]
	totalTime := sw.metrics["total"][0]

	hNodeMin := time.Duration(0)
	hNodeMax := time.Duration(0)
	hNodeAvg := time.Duration(0)
	hNodeTotal := time.Duration(0)

	iTreeMin := time.Duration(0)
	iTreeMax := time.Duration(0)
	iTreeAvg := time.Duration(0)
	iTreeTotal := time.Duration(0)

	for _, duration := range handleTimeMetrics {
		hNodeTotal += duration
		if hNodeMax == 0 || hNodeMax < duration {
			hNodeMax = duration
		}
		if hNodeMin == 0 || hNodeMin > duration {
			hNodeMin = duration
		}
	}
	hNodeAvg = hNodeTotal / time.Duration(len(handleTimeMetrics))

	for _, duration := range iterateTreeMetrics {
		iTreeTotal += duration
		if iTreeMax == 0 || iTreeMax < duration {
			iTreeMax = duration
		}
		if iTreeMin == 0 || iTreeMin > duration {
			iTreeMin = duration
		}
	}
	iTreeAvg = iTreeTotal / time.Duration(len(iterateTreeMetrics))

	sw.csvWriter.Write([]string{
		fmt.Sprint(sw.TotalRuns),
		fmt.Sprint(sw.headers["NumNodes"]),
		fmt.Sprint(sw.headers["NumMetaNodes"]),
		fmt.Sprint(sw.headers["TreesNum"]),
		fmt.Sprint(sw.headers["TreeDepth"]),
		fmt.Sprint(sw.headers["BranchMaxFactor"]),
		fmt.Sprint(sw.headers["NumTestWorkers"]),
		fmt.Sprint(hNodeMin.Seconds()),
		fmt.Sprint(hNodeMax.Seconds()),
		fmt.Sprint(hNodeAvg.Seconds()),
		fmt.Sprint(hNodeTotal.Seconds()),
		fmt.Sprint(iTreeMin.Seconds()),
		fmt.Sprint(iTreeMax.Seconds()),
		fmt.Sprint(iTreeAvg.Seconds()),
		fmt.Sprint(iTreeTotal.Seconds()),
		fmt.Sprint(totalTime.Seconds()),
	})

	sw.csvWriter.Flush()

	log.Info("Report generated")

}

func (sw *StatsWriter) setCsvSchema() {
	sw.csvWriter.Write([]string{"N", "num_nodes", "num_metanodes", "tree_num", "tree_depth", "branch_factor", "test_workers", "handle_node_min", "handle_node_max", "handle_node_avg", "handle_node_total", "iterate_tree_min", "iterate_tree_max", "iterage_tree_avg", "iterate_tree_total", "total_time"})
}

func (sw *StatsWriter) Clear() {
	for k := range sw.metrics {
		delete(sw.metrics, k)
	}

	for k := range sw.errorLogs {
		delete(sw.errorLogs, k)
	}

	for k := range sw.headers {
		delete(sw.headers, k)
	}
}
