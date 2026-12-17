package repository

import (
	"testing"

	"hivemtk-user/internal/pkg/dbstate"

	"gorm.io/gorm"
)

func TestNewProfileSubjectProgressRepositoryForBatch_PreservesDatabaseSelection(t *testing.T) {
	previousDatabase := dbstate.Get()
	defaultDatabase := &gorm.DB{}
	batchDatabase := &gorm.DB{}
	dbstate.Set(defaultDatabase)
	t.Cleanup(func() { dbstate.Set(previousDatabase) })
	for _, scenario := range []struct {
		name             string
		batchRepository  *ProfileBatchRepository
		expectedDatabase *gorm.DB
	}{
		{name: "nil_batch_uses_default", expectedDatabase: defaultDatabase},
		{name: "batch_preserves_database", batchRepository: NewProfileBatchRepositoryWithDB(batchDatabase), expectedDatabase: batchDatabase},
		{name: "nil_database_uses_default", batchRepository: NewProfileBatchRepositoryWithDB(nil), expectedDatabase: defaultDatabase},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			progressRepository := NewProfileSubjectProgressRepositoryForBatch(scenario.batchRepository)
			if progressRepository == nil || progressRepository.database != scenario.expectedDatabase {
				t.Fatalf("构造器应保留原数据库句柄选择，实际 %+v，期望句柄 %p", progressRepository, scenario.expectedDatabase)
			}
		})
	}
}
