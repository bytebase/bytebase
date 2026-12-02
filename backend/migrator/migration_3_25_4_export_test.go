package migrator

// Migrate3_25_4 exposes the data masking v1 migration to migrator_test.
var Migrate3_25_4 = migrate3_25_4

// SetMigration3_25_4BatchSize sets how many database catalogs a page reads.
func SetMigration3_25_4BatchSize(size int) (restore func()) {
	previous := migration3_25_4BatchSize
	migration3_25_4BatchSize = size
	return func() { migration3_25_4BatchSize = previous }
}
