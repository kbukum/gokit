package repository_test

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/kbukum/gokit/database/query"
	repository "github.com/kbukum/gokit/database/repository"
	apperrors "github.com/kbukum/gokit/errors"
)

func TestReadRepositoryConcurrentScopedLists(t *testing.T) {
	t.Parallel()
	db := setupTestDB(t)
	pool, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := pool.Close(); err != nil {
			t.Error(err)
		}
	})
	seedModel(t, db, "1", "tenant-a", 30)
	seedModel(t, db, "2", "tenant-a", 40)
	seedModel(t, db, "3", "tenant-b", 50)
	scoped := db.Where("name = ?", "tenant-a")
	repo := repository.NewReadRepository[testModel, string](scoped, "test")
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for range 10 {
				page, err := repo.List(t.Context(), query.Params{}, query.Config{})
				if err != nil {
					t.Error(err)
					return
				}
				if len(page.Data) != 2 || page.Pagination.Total != 2 {
					t.Errorf("offset scope lost: %+v", page)
					return
				}
				cursor, err := repo.ListCursor(t.Context(), query.CursorParams{}, query.CursorConfig{
					Scope: "tenant-a", OrderBy: "age", UniqueBy: "id",
				})
				if err != nil {
					t.Error(err)
					return
				}
				if len(cursor.Data) != 2 {
					t.Errorf("cursor scope lost: %+v", cursor)
					return
				}
				count, err := repo.Count(t.Context())
				if err != nil || count != 2 {
					t.Errorf("count scope lost: %d, %v", count, err)
					return
				}
			}
		})
	}
	wg.Wait()
}

func TestReadRepository_ListUsesQueryBuilder(t *testing.T) {
	db := setupTestDB(t)
	seedModel(t, db, "1", "Alice", 30)
	seedModel(t, db, "2", "Bob", 20)
	seedModel(t, db, "3", "Bea", 25)
	repo := repository.NewReadRepository[testModel, string](db, "test")

	params := query.Params{Page: 1, PageSize: 10, SortBy: "age", SortOrder: "desc"}
	params.AddCondition("age", query.OpGte, "25")
	res, err := repo.List(context.Background(), params, query.Config{AllowedFilters: []string{"age"}, AllowedSortFields: []string{"age"}})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if res.Pagination.Total != 2 || len(res.Data) != 2 || res.Data[0].Age != 30 {
		t.Fatalf("List result = %+v", res)
	}
}

func TestReadRepository_GetByID(t *testing.T) {
	db := setupTestDB(t)
	repo := repository.NewReadRepository[testModel, string](db, "test")
	seedModel(t, db, "r1", "Alice", 30)

	ctx := context.Background()

	t.Run("found", func(t *testing.T) {
		got, err := repo.GetByID(ctx, "r1")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got.Name != "Alice" {
			t.Errorf("Name = %q, want %q", got.Name, "Alice")
		}
	})

	t.Run("not found returns nil", func(t *testing.T) {
		got, err := repo.GetByID(ctx, "missing")
		if err != nil {
			t.Fatalf("expected nil error for not-found, got: %v", err)
		}
		if got != nil {
			t.Fatal("expected nil result for not-found")
		}
	})
}

func TestReadRepository_FindOneBy(t *testing.T) {
	db := setupTestDB(t)
	repo := repository.NewReadRepository[testModel, string](db, "test")
	seedModel(t, db, "r1", "Alice", 30)

	ctx := context.Background()

	t.Run("found", func(t *testing.T) {
		got, err := repo.FindOneBy(ctx, "name", "Alice")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got.ID != "r1" {
			t.Errorf("ID = %q, want %q", got.ID, "r1")
		}
	})

	t.Run("unsafe column is rejected", func(t *testing.T) {
		got, err := repo.FindOneBy(ctx, "1=1 OR name", "Nobody")
		var appErr *apperrors.AppError
		if !errors.As(err, &appErr) || appErr.Code != apperrors.ErrCodeInvalidInput || got != nil {
			t.Fatalf("FindOneBy() = %v, %v; want invalid input", got, err)
		}
	})

	t.Run("not found returns nil", func(t *testing.T) {
		got, err := repo.FindOneBy(ctx, "name", "Nobody")
		if err != nil {
			t.Fatalf("expected nil error for not-found, got: %v", err)
		}
		if got != nil {
			t.Fatal("expected nil result for not-found")
		}
	})
}

func TestReadRepository_ListFiltered(t *testing.T) {
	db := setupTestDB(t)
	repo := repository.NewReadRepository[testModel, string](db, "test")
	seedModel(t, db, "r1", "Alice", 30)
	seedModel(t, db, "r2", "Bob", 30)
	seedModel(t, db, "r3", "Carol", 25)

	ctx := context.Background()

	params := query.Params{}
	params.AddCondition("age", query.OpEq, "30")
	got, err := repo.List(ctx, params, query.Config{AllowedFilters: []string{"age"}})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(got.Data) != 2 {
		t.Errorf("got %d results, want 2", len(got.Data))
	}
}

func TestReadRepository_Count(t *testing.T) {
	db := setupTestDB(t)
	repo := repository.NewReadRepository[testModel, string](db, "test")
	seedModel(t, db, "r1", "Alice", 30)
	seedModel(t, db, "r2", "Bob", 25)

	ctx := context.Background()

	count, err := repo.Count(ctx)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if count != 2 {
		t.Errorf("Count = %d, want 2", count)
	}
}

func TestReadRepository_DB(t *testing.T) {
	db := setupTestDB(t)
	repo := repository.NewReadRepository[testModel, string](db, "test")
	if repo.DB() == nil {
		t.Error("DB() should not be nil")
	}
}

func TestReadRepository_Resource(t *testing.T) {
	db := setupTestDB(t)
	repo := repository.NewReadRepository[testModel, string](db, "my_resource")
	if got := repo.Resource(); got != "my_resource" {
		t.Errorf("Resource() = %q, want %q", got, "my_resource")
	}
}

func TestReadRepository_WithTx(t *testing.T) {
	db := setupTestDB(t)
	repo := repository.NewReadRepository[testModel, string](db, "test")

	tx := db.Begin()
	defer tx.Rollback()

	txRepo := repo.WithTx(tx)
	if txRepo.DB() == repo.DB() {
		t.Error("WithTx should return repo with different DB")
	}
	if txRepo.Resource() != repo.Resource() {
		t.Error("WithTx should preserve resource name")
	}
}

func TestReadRepository_WithIDField(t *testing.T) {
	db := setupTestDB(t)
	// Use custom ID field name (still maps to the "id" column via gorm tag,
	// but tests that WithIDField option is wired correctly)
	repo := repository.NewReadRepository[testModel, string](db, "test", repository.WithIDField("id"))
	seedModel(t, db, "custom1", "Test", 1)

	ctx := context.Background()
	got, err := repo.GetByID(ctx, "custom1")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.Name != "Test" {
		t.Errorf("Name = %q, want %q", got.Name, "Test")
	}
}
