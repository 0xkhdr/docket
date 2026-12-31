package workspace

import (
	"context"
	"database/sql/driver"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// Sync every newly created directory entry, not just the final workspace root.
func mkdirDurable(dir string) error {
	st, err := os.Stat(dir)
	if err == nil {
		if !st.IsDir() {
			return fmt.Errorf("%w: not a directory: %s", ErrInvalid, dir)
		}
		return nil
	}
	parent := filepath.Dir(dir)
	if !errors.Is(err, os.ErrNotExist) || parent == dir {
		return err
	}
	if err := mkdirDurable(parent); err != nil {
		return err
	}
	if err := os.Mkdir(dir, 0700); err != nil && !errors.Is(err, os.ErrExist) {
		return err
	}
	f, err := os.Open(parent)
	if err != nil {
		return err
	}
	return errors.Join(f.Sync(), f.Close())
}

func checkRoot(root *os.Root, name string) error {
	pinned, err := root.Stat(".")
	if err != nil {
		return err
	}
	current, err := os.Lstat(name)
	if err != nil || !os.SameFile(pinned, current) {
		return fmt.Errorf("%w: workspace directory moved or replaced: %s", ErrIntegrity, name)
	}
	return nil
}

func checkFile(root *os.Root, name string, original os.FileInfo) error {
	st, err := root.Lstat(name)
	if err != nil || !st.Mode().IsRegular() || !os.SameFile(original, st) {
		return fmt.Errorf("%w: workspace file moved or replaced: %s", ErrIntegrity, name)
	}
	return nil
}

func (s *Store) checkIdentity() error {
	if err := checkRoot(s.root, s.path); err != nil {
		return err
	}
	return checkFile(s.root, databaseName, s.dbInfo)
}

// Pools may open a physical connection long after Open. SQLite uses a path,
// whereas the document root is pinned; check at the actual connection boundary.
type guardedConnector struct {
	driver driver.Driver
	dsn    string
	guard  func() error
}

func (c guardedConnector) Driver() driver.Driver { return c.driver }

func (c guardedConnector) Connect(ctx context.Context) (driver.Conn, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := c.guard(); err != nil {
		return nil, err
	}
	conn, err := c.driver.Open(c.dsn)
	if err != nil {
		return nil, err
	}
	if err := c.guard(); err != nil {
		return nil, errors.Join(err, conn.Close())
	}
	return conn, nil
}
