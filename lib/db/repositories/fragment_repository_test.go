package repositories

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"metagraph-db/lib/db/entities"
	"metagraph-db/lib/storage"
)

func TestFragmentRepository_StructHasFourStorageManagers(t *testing.T) {
	repoType := reflect.TypeOf(&FragmentRepository{})
	expectedFields := []string{
		"fragmentStore",
		"nodeMembershipStore",
		"edgeMembershipStore",
		"reverseStore",
	}

	for _, fieldName := range expectedFields {
		field, found := repoType.Elem().FieldByName(fieldName)
		if !found {
			t.Errorf("FragmentRepository should have field %s", fieldName)
			continue
		}
		expectedType := "*storage.PebbleStore"
		if field.Type.String() != expectedType {
			t.Errorf("Field %s should be of type %s, got %s", fieldName, expectedType, field.Type.String())
		}
	}
}

func TestFragmentRepository_NewInitializesAllStores(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "fragment_repo_test")
	if err != nil {
		t.Fatalf("Failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	repo, err := NewFragmentRepository(tempDir)
	if err != nil {
		t.Fatalf("NewFragmentRepository failed: %v", err)
	}
	defer repo.Close()

	if repo.fragmentStore == nil {
		t.Error("fragmentStore should not be nil")
	}
	if repo.nodeMembershipStore == nil {
		t.Error("nodeMembershipStore should not be nil")
	}
	if repo.edgeMembershipStore == nil {
		t.Error("edgeMembershipStore should not be nil")
	}
	if repo.reverseStore == nil {
		t.Error("reverseStore should not be nil")
	}
}

func TestFragmentRepository_OpensSingleDatabase(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "fragment_repo_test")
	if err != nil {
		t.Fatalf("Failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	repo, err := NewFragmentRepository(tempDir)
	if err != nil {
		t.Fatalf("NewFragmentRepository failed: %v", err)
	}
	defer repo.Close()

	if _, err := os.Stat(filepath.Join(tempDir, "CURRENT")); err != nil {
		t.Fatalf("Pebble manifest pointer: %v", err)
	}
}

func TestFragmentRepository_AllManagersOpenSuccessfully(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "fragment_repo_test")
	if err != nil {
		t.Fatalf("Failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	repo, err := NewFragmentRepository(tempDir)
	if err != nil {
		t.Fatalf("NewFragmentRepository failed: %v", err)
	}
	defer repo.Close()

	stores := []struct {
		name  string
		store *storage.PebbleStore
	}{
		{"fragmentStore", repo.fragmentStore},
		{"nodeMembershipStore", repo.nodeMembershipStore},
		{"edgeMembershipStore", repo.edgeMembershipStore},
		{"reverseStore", repo.reverseStore},
	}

	for _, s := range stores {
		if s.store == nil {
			t.Errorf("%s is nil", s.name)
			continue
		}
	}
}

func TestFragmentRepository_CloseClosesAllManagers(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "fragment_repo_test")
	if err != nil {
		t.Fatalf("Failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	repo, err := NewFragmentRepository(tempDir)
	if err != nil {
		t.Fatalf("NewFragmentRepository failed: %v", err)
	}

	err = repo.Close()
	if err != nil {
		t.Errorf("Close() should not return error, got: %v", err)
	}
}

func TestFragmentRepository_ConstructorWithNonExistentDirectory(t *testing.T) {
	nonExistentDir := filepath.Join(t.TempDir(), "new-db")
	repo, err := NewFragmentRepository(nonExistentDir)
	if err != nil {
		t.Errorf("NewFragmentRepository should succeed with non-existent dir, got: %v", err)
	}
	if repo != nil {
		defer repo.Close()
	}
}

func TestFragmentRepository_StoreAccessAfterClose(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "fragment_repo_test")
	if err != nil {
		t.Fatalf("Failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	repo, err := NewFragmentRepository(tempDir)
	if err != nil {
		t.Fatalf("NewFragmentRepository failed: %v", err)
	}

	fragment := &entities.Fragment{}
	fragment.SetGraphId(entities.NewFragment(nil, nil).Id)

	err = repo.Close()
	if err != nil {
		t.Fatalf("Close() failed: %v", err)
	}

	err = repo.Set(fragment)
	if err == nil {
		t.Error("Operations after close should fail")
	}
}

func TestFragmentRepository_StoresAreIndependent(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "fragment_repo_test")
	if err != nil {
		t.Fatalf("Failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	repo, err := NewFragmentRepository(tempDir)
	if err != nil {
		t.Fatalf("NewFragmentRepository failed: %v", err)
	}
	defer repo.Close()

	if repo.fragmentStore == repo.nodeMembershipStore {
		t.Error("fragmentStore and nodeMembershipStore should be different instances")
	}
	if repo.nodeMembershipStore == repo.edgeMembershipStore {
		t.Error("nodeMembershipStore and edgeMembershipStore should be different instances")
	}
	if repo.edgeMembershipStore == repo.reverseStore {
		t.Error("edgeMembershipStore and reverseStore should be different instances")
	}
	if repo.reverseStore == repo.fragmentStore {
		t.Error("reverseStore and fragmentStore should be different instances")
	}
}
