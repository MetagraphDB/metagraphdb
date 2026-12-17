package repositories

import (
	"context"
	"errors"
	"testing"
	"time"
)

// Отмена ожидания должна действовать и для старшей транзакции,
// которая потребовала остановить младшего владельца блокировки.
func TestOlderLockWaitHonorsContext(t *testing.T) {
	for _, test := range []struct {
		name         string
		readerWaiter bool
		readerHolder bool
	}{
		{name: "читатель_после_писателя", readerWaiter: true},
		{name: "писатель_после_писателя"},
		{name: "писатель_после_читателя", readerHolder: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			lm := NewLockManager(true)
			id := testID(123)
			holder := testCtx("02")
			var err error
			if test.readerHolder {
				err = lm.RLock(id, holder)
			} else {
				err = lm.WLock(id, holder)
			}
			if err != nil {
				t.Fatal(err)
			}
			waiter, cancel := context.WithTimeout(testCtx("01"), 30*time.Millisecond)
			defer cancel()
			result := make(chan error, 1)
			go func() {
				if test.readerWaiter {
					result <- lm.RLock(id, waiter)
				} else {
					result <- lm.WLock(id, waiter)
				}
			}()
			select {
			case err := <-result:
				lm.Unlock(id, holder)
				if !errors.Is(err, context.DeadlineExceeded) {
					t.Fatalf("ожидалась отмена по сроку, получено %v", err)
				}
			case <-time.After(200 * time.Millisecond):
				lm.Unlock(id, holder)
				<-result // Завершить проверяемую горутину перед выходом.
				lm.Unlock(id, waiter)
				t.Fatal("старшая транзакция игнорирует отмену контекста")
			}
		})
	}
}
