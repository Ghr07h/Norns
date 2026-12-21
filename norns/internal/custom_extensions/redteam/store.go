package redteam

import (
	"context"
	"database/sql"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Ghr07h/norns/norns/internal/domain"
	_ "modernc.org/sqlite"
)

const applicationID = 0x4e525431 // NRT1, independent of the Norns protocol DB.

type Store struct{ Root string }

func storageError(err error) error {
	return domain.Wrap("REDTEAM_STORAGE_ERROR", "cannot access the Redteam asset registry", err)
}

// Reads do not initialize directories or databases. Add alone initializes the
// registry; Cover cannot silently create an empty registry for unknown assets.
func (s Store) open(create, readonly bool) (*sql.DB, error) {
	root, err := filepath.Abs(s.Root)
	if err != nil {
		return nil, storageError(err)
	}
	info, err := os.Stat(root)
	if err != nil || !info.IsDir() {
		return nil, invalid("workspace must be an existing directory")
	}
	directory := filepath.Join(root, ".norns-redteam")
	if create {
		if err = os.Mkdir(directory, 0700); err != nil && !os.IsExist(err) {
			return nil, storageError(err)
		}
	}
	info, err = os.Lstat(directory)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, storageError(err)
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return nil, invalid(".norns-redteam must be a real directory, not a symlink")
	}
	path := filepath.Join(directory, "assets.sqlite")
	if create {
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err == nil {
			err = f.Close()
		}
		if err != nil && !os.IsExist(err) {
			return nil, storageError(err)
		}
	}
	info, err = os.Lstat(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, storageError(err)
	}
	if !info.Mode().IsRegular() {
		return nil, invalid("asset database must be a regular file, not a symlink")
	}
	mode := "rw"
	if readonly {
		mode = "ro"
	}
	u := url.URL{Scheme: "file", Path: filepath.ToSlash(path)}
	query := url.Values{"mode": {mode}, "_pragma": {"busy_timeout(5000)"}}
	u.RawQuery = query.Encode()
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		return nil, storageError(err)
	}
	db.SetMaxOpenConns(1)
	return db, nil
}

func validateSchema(ctx context.Context, conn *sql.Conn, initialize bool) error {
	var app, version int
	if err := conn.QueryRowContext(ctx, "PRAGMA application_id").Scan(&app); err != nil {
		return err
	}
	if err := conn.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	if initialize && app == 0 && version == 0 {
		var count int
		if err := conn.QueryRowContext(ctx, "SELECT COUNT(*) FROM sqlite_master WHERE name NOT LIKE 'sqlite_%'").Scan(&count); err != nil {
			return err
		}
		if count != 0 {
			return errors.New("unrecognized database schema")
		}
		_, err := conn.ExecContext(ctx, `
CREATE TABLE assets (
 uri TEXT PRIMARY KEY, host TEXT NOT NULL, service TEXT NOT NULL,
 protocol TEXT NOT NULL, path TEXT NOT NULL,
 is_web INTEGER CHECK(is_web IN (0, 1) OR is_web IS NULL),
 covered INTEGER NOT NULL DEFAULT 0 CHECK(covered IN (0, 1)),
 created_at TEXT NOT NULL, updated_at TEXT NOT NULL
);
CREATE TABLE asset_info (
 id INTEGER PRIMARY KEY, uri TEXT NOT NULL, info TEXT NOT NULL,
 UNIQUE(uri, info)
);
PRAGMA application_id = 1314018353;
PRAGMA user_version = 2;
`)
		return err
	}
	if app != applicationID || version != 2 {
		return errors.New("unrecognized or unsupported asset registry schema")
	}
	return nil
}

type Mutation struct {
	Assets    []string `json:"assets"`
	Added     int      `json:"added"`
	Updated   int      `json:"updated"`
	Unchanged int      `json:"unchanged"`
}

func (s Store) mutate(ctx context.Context, initialize bool, action func(*sql.Conn) error) error {
	db, err := s.open(initialize, false)
	if err != nil {
		return err
	}
	if db == nil {
		return domain.NewError("ASSET_NOT_FOUND", "asset registry is empty")
	}
	defer db.Close()
	conn, err := db.Conn(ctx)
	if err != nil {
		return storageError(err)
	}
	defer conn.Close()
	if _, err = conn.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		return storageError(err)
	}
	defer conn.ExecContext(context.Background(), "ROLLBACK")
	if err = validateSchema(ctx, conn, initialize); err != nil {
		return storageError(err)
	}
	if err = action(conn); err != nil {
		var de *domain.Error
		if errors.As(err, &de) {
			return err
		}
		return storageError(err)
	}
	if _, err = conn.ExecContext(ctx, "COMMIT"); err != nil {
		return storageError(err)
	}
	return nil
}

func (s Store) Add(ctx context.Context, inputs []Input) (Mutation, error) {
	result := Mutation{Assets: []string{}}
	if len(inputs) == 0 {
		return result, invalid("at least one asset is required")
	}
	// Normalize the whole batch before touching disk. Multiple rows for one
	// canonical URI contribute distinct info snippets in their input order.
	entries := map[string]URI{}
	infos := map[string][]string{}
	for _, input := range inputs {
		u, err := ParseURI(input.URI)
		if err != nil {
			return result, err
		}
		entries[u.URI] = u
		if strings.TrimSpace(input.Info) != "" {
			infos[u.URI] = append(infos[u.URI], input.Info)
		}
	}
	result.Assets = sortedKeys(entries)
	err := s.mutate(ctx, true, func(conn *sql.Conn) error {
		now := time.Now().UTC().Format(time.RFC3339Nano)
		for _, key := range result.Assets {
			u := entries[key]
			insert, err := conn.ExecContext(ctx, `INSERT INTO assets(uri,host,service,protocol,path,is_web,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?) ON CONFLICT(uri) DO NOTHING`, u.URI, u.Host, u.Service, u.Protocol, u.Path, u.IsWeb, now, now)
			if err != nil {
				return err
			}
			added, _ := insert.RowsAffected()
			changed := false
			for _, info := range infos[key] {
				insert, err := conn.ExecContext(ctx, "INSERT INTO asset_info(uri,info) VALUES(?,?) ON CONFLICT(uri,info) DO NOTHING", key, info)
				if err != nil {
					return err
				}
				count, _ := insert.RowsAffected()
				changed = changed || count != 0
			}
			if added != 0 {
				result.Added++
			} else if changed {
				result.Updated++
				if _, err := conn.ExecContext(ctx, "UPDATE assets SET updated_at=? WHERE uri=?", now, key); err != nil {
					return err
				}
			} else {
				result.Unchanged++
			}
		}
		return nil
	})
	return result, err
}

func (s Store) Cover(ctx context.Context, inputs []Input) (Mutation, error) {
	result := Mutation{Assets: []string{}}
	if len(inputs) == 0 {
		return result, invalid("at least one asset is required")
	}
	keys := map[string]bool{}
	for _, input := range inputs {
		u, err := ParseURI(input.URI)
		if err != nil {
			return result, err
		}
		if !u.IsWebAsset() {
			return result, invalid("coverage applies only to assets with is_web=true")
		}
		keys[u.URI] = true
	}
	result.Assets = sortedKeys(keys)
	err := s.mutate(ctx, false, func(conn *sql.Conn) error {
		now := time.Now().UTC().Format(time.RFC3339Nano)
		for _, key := range result.Assets {
			var covered bool
			var web sql.NullBool
			err := conn.QueryRowContext(ctx, "SELECT covered,is_web FROM assets WHERE uri=?", key).Scan(&covered, &web)
			if errors.Is(err, sql.ErrNoRows) {
				e := domain.NewError("ASSET_NOT_FOUND", "cannot cover an unregistered asset")
				e.Details["uri"] = key
				return e
			}
			if err != nil {
				return err
			}
			if !web.Valid || !web.Bool {
				return invalid("coverage applies only to assets with is_web=true")
			}
			if covered {
				result.Unchanged++
				continue
			}
			if _, err = conn.ExecContext(ctx, "UPDATE assets SET covered=1, updated_at=? WHERE uri=?", now, key); err != nil {
				return err
			}
			result.Updated++
		}
		return nil
	})
	return result, err
}

func (s Store) Read(ctx context.Context) ([]Asset, error) {
	assets := []Asset{}
	db, err := s.open(false, true)
	if err != nil || db == nil {
		return assets, err
	}
	defer db.Close()
	conn, err := db.Conn(ctx)
	if err != nil {
		return nil, storageError(err)
	}
	defer conn.Close()
	if _, err = conn.ExecContext(ctx, "BEGIN"); err != nil {
		return nil, storageError(err)
	}
	defer conn.ExecContext(context.Background(), "ROLLBACK")
	if err = validateSchema(ctx, conn, false); err != nil {
		return nil, storageError(err)
	}
	rows, err := conn.QueryContext(ctx, "SELECT uri,host,service,protocol,path,is_web,covered,created_at,updated_at FROM assets ORDER BY uri")
	if err != nil {
		return nil, storageError(err)
	}
	for rows.Next() {
		var a Asset
		var web sql.NullBool
		if err = rows.Scan(&a.URI.URI, &a.Host, &a.Service, &a.Protocol, &a.Path, &web, &a.Covered, &a.CreatedAt, &a.UpdatedAt); err != nil {
			break
		}
		if web.Valid {
			a.IsWeb = &web.Bool
		}
		assets = append(assets, a)
	}
	if err == nil {
		err = rows.Err()
	}
	rows.Close()
	if err != nil {
		return nil, storageError(err)
	}
	indices := map[string]int{}
	for i := range assets {
		indices[assets[i].URI.URI] = i
	}
	rows, err = conn.QueryContext(ctx, "SELECT uri,info FROM asset_info ORDER BY id")
	if err != nil {
		return nil, storageError(err)
	}
	defer rows.Close()
	for rows.Next() {
		var key, info string
		if err = rows.Scan(&key, &info); err != nil {
			return nil, storageError(err)
		}
		index, ok := indices[key]
		if !ok {
			return nil, storageError(errors.New("asset info refers to a missing asset"))
		}
		if assets[index].Info != "" {
			assets[index].Info += "\n\n"
		}
		assets[index].Info += info
	}
	if err = rows.Err(); err != nil {
		return nil, storageError(err)
	}
	return assets, nil
}
