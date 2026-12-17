package concurrency

import (
	"metagraph-db/lib/utils"
	"sync"

	log "github.com/sirupsen/logrus"
)

type Arguments []interface{}

type WorkerPool struct {
	numWorkers int
	wg         *sync.WaitGroup
	jobsChan   chan Arguments
	workerFunc func(Arguments)
}

func NewWorkerPool(numWorkers int, workerFunc func(Arguments)) *WorkerPool {
	return &WorkerPool{
		numWorkers: numWorkers,
		wg:         &sync.WaitGroup{},
		jobsChan:   make(chan Arguments),
		workerFunc: workerFunc,
	}
}

func (r *WorkerPool) Apply(args Arguments) {
	r.wg.Add(1)
	r.jobsChan <- args
}

func (r *WorkerPool) worker(id string) {
	for job := range r.jobsChan {
		log.WithField("workerId", id).Debugf("Started task with args %+v", job)
		r.workerFunc(job)
		r.wg.Done()
	}
}

func (r *WorkerPool) Run() {
	for i := 0; i < r.numWorkers; i++ {
		workerId := utils.GetBase36(4)
		go r.worker(workerId)
	}
}

func (r *WorkerPool) Finish() {
	close(r.jobsChan)
	r.wg.Wait()
}
