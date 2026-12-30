package db

import "context"

var MigrationLockID = migrationLockID

func (d *DB) MigrateTo(ctx context.Context, version int64) error {
	p, err := d.migrator(ctx)
	if err != nil {
		return err
	}
	_, err = p.UpTo(ctx, version)
	return err
}
