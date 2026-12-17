package repositories

import (
	"context"
	"errors"
	"metagraph-db/lib/db/graphid"
	"testing"
	"time"
)

func TestWoundPersistsUntilAllLocksReleased(t *testing.T) {
	lm := NewLockManager(true)
	older, younger := testCtx("01"), testCtx("02")
	a, b, c := testID(301), testID(302), testID(303)
	for _, id := range []graphid.GraphID{a, b} {
		if err := lm.WLock(id, younger); err != nil {
			t.Fatal(err)
		}
		defer lm.Unlock(id, younger)
	}
	lm.mu.Lock()
	abort := lm.transactions["02"].abortCh
	lm.mu.Unlock()
	done := make(chan error, 1)
	go func() { done <- lm.WLock(b, older) }()
	select {
	case <-abort:
	case <-time.After(time.Second):
		t.Fatal("нет сигнала отмены")
	}
	lm.Unlock(b, younger)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	defer lm.Unlock(b, older)
	for i := 0; i < 2; i++ {
		if err := lm.WLock(c, younger); !errors.Is(err, ErrLockPreempted) {
			t.Fatalf("отмена потеряна после частичного освобождения: %v", err)
		}
	}
	lm.Unlock(a, younger)
	if err := lm.WLock(c, younger); err != nil {
		t.Fatalf("завершённая транзакция оставила отмену: %v", err)
	}
	lm.Unlock(c, younger)
	lm.Unlock(b, older)
	lm.mu.Lock()
	defer lm.mu.Unlock()
	if len(lm.transactions) != 0 || len(lm.locks) != 0 {
		t.Fatal("состояние транзакций осталось после освобождения")
	}
}

func TestCanceledWaitReleasesTransactionState(t *testing.T) {
	lm := NewLockManager(true)
	holder := testCtx("01")
	id := testID(304)
	if err := lm.WLock(id, holder); err != nil {
		t.Fatal(err)
	}
	defer lm.Unlock(id, holder)
	ctx, cancel := context.WithCancel(testCtx("02"))
	cancel()
	if err := lm.WLock(id, ctx); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	lm.mu.Lock()
	if len(lm.transactions) != 1 {
		t.Error("отменённое ожидание оставило состояние транзакции")
	}
	lm.mu.Unlock()
	lm.Unlock(id, holder)
	lm.mu.Lock()
	defer lm.mu.Unlock()
	if len(lm.transactions) != 0 || len(lm.locks) != 0 {
		t.Fatal("состояние осталось после освобождения владельца")
	}
}

func TestWoundWaitBreaksCrossEntityCycle(t *testing.T) {
	for _, readWait := range []bool{false, true} {
		t.Run(map[bool]string{false: "запись", true: "чтение"}[readWait], func(t *testing.T) {
			lm := NewLockManager(true)
			older, younger := testCtx("01"), testCtx("02")
			a, b := testID(201), testID(202)
			if err := lm.WLock(a, older); err != nil {
				t.Fatal(err)
			}
			if err := lm.WLock(b, younger); err != nil {
				t.Fatal(err)
			}
			defer lm.Unlock(a, older)
			defer lm.Unlock(b, older)
			defer lm.Unlock(b, younger)

			youngerDone := make(chan error, 1)
			go func() {
				err := lm.WLock(a, younger)
				lm.Unlock(b, younger)
				lm.Unlock(a, younger)
				youngerDone <- err
			}()
			olderDone := make(chan error, 1)
			go func() {
				if readWait {
					olderDone <- lm.RLock(b, older)
				} else {
					olderDone <- lm.WLock(b, older)
				}
			}()

			select {
			case err := <-youngerDone:
				if !errors.Is(err, ErrLockPreempted) {
					t.Fatalf("ожидалась отмена младшей транзакции, получено %v", err)
				}
			case <-time.After(200 * time.Millisecond):
				lm.Unlock(a, older)
				<-youngerDone
				<-olderDone
				t.Fatal("отмена на другом объекте не разорвала цикл блокировок")
			}
			select {
			case err := <-olderDone:
				if err != nil {
					t.Fatal(err)
				}
			case <-time.After(time.Second):
				t.Fatal("старшая транзакция не получила освобождённую блокировку")
			}
			lm.Unlock(a, older)
			lm.Unlock(b, older)
			if lm.IsLocked(a, older) || lm.IsLocked(b, older) {
				t.Fatal("блокировки остались после завершения")
			}
		})
	}
}
