package main

// db.go — 回收站数据库（SQLite, 纯 Go, 静态）。
// 自己维护垃圾桶：记录 {orig, trash_path, deleted_at, size}，按删除时间排序/查询。
// 垃圾文件在磁盘（分区桶/统一桶），清单在 DB。

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite"
)

var (
	db       *sql.DB
	dbFailed bool // 一次失败后不再反复尝试
)

// dataDir 返回数据目录 ~/.local/share/rmguard。
func dataDir() string {
	if xdg := os.Getenv("XDG_DATA_HOME"); xdg != "" {
		return filepath.Join(xdg, "rmguard")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".local", "share", "rmguard")
}

// sqlOpenFn 是可注入的 sql.Open（测试可模拟打开失败）。
var sqlOpenFn = sql.Open

// openDB 打开/初始化数据库。
func openDB() (*sql.DB, error) {
	if db != nil {
		return db, nil
	}
	if dbFailed {
		return nil, fmt.Errorf("数据库不可用")
	}
	dir := dataDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		dbFailed = true
		return nil, err
	}
	path := filepath.Join(dir, "trash.db")
	d, err := sqlOpenFn("sqlite", path+"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)")
	if err != nil {
		dbFailed = true
		return nil, err
	}
	if _, err := d.Exec(`CREATE TABLE IF NOT EXISTS trash (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		orig TEXT NOT NULL,
		trash_path TEXT NOT NULL,
		deleted_at TEXT NOT NULL,
		size INTEGER DEFAULT 0,
		policy TEXT DEFAULT ''
	)`); err != nil {
		dbFailed = true
		return nil, err
	}
	db = d
	return d, nil
}

// recordMove 记录一条删除（进 DB）。
func recordMove(orig, trash string) error {
	d, err := openDB()
	if err != nil {
		return err
	}
	var size int64
	if st, err := os.Lstat(trash); err == nil {
		size = st.Size()
	}
	cfg, _ := loadConfig()
	_, err = d.Exec("INSERT INTO trash(orig, trash_path, deleted_at, size, policy) VALUES(?,?,?,?,?)",
		orig, trash, time.Now().Format(time.RFC3339), size, cfg.Policy)
	return err
}

// loadAllEntries 按删除时间排序返回全部条目。
func loadAllEntries() ([]entry, error) {
	d, err := openDB()
	if err != nil {
		return nil, err
	}
	rows, err := d.Query("SELECT orig, trash_path, deleted_at, size FROM trash ORDER BY deleted_at")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []entry
	for rows.Next() {
		var e entry
		if err := rows.Scan(&e.Orig, &e.Trash, &e.Time, &e.Size); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// removeEntryByTrash 删除某条记录（还原/真删后调用）。
func removeEntryByTrash(trash string) error {
	d, err := openDB()
	if err != nil {
		return err
	}
	_, err = d.Exec("DELETE FROM trash WHERE trash_path=?", trash)
	return err
}

// dbCount 返回记录数（status）。
func dbCount() int {
	d, err := openDB()
	if err != nil {
		return 0
	}
	var n int
	d.QueryRow("SELECT COUNT(*) FROM trash").Scan(&n)
	return n
}
