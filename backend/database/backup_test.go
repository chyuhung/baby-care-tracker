package database

import (
	"database/sql"
	"os"
	"path/filepath"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

// 备份是「数据不可再生」防线，必须证明三件事：快照可读、内容是最新的、轮转不越界。
func TestSnapshotReadableAndFresh(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "app.db")
	if err := InitDB(dbPath); err != nil {
		t.Fatalf("InitDB: %v", err)
	}
	defer DB.Close()
	if err := InitBackups(dbPath); err != nil {
		t.Fatalf("InitBackups: %v", err)
	}

	if _, err := DB.Exec("INSERT INTO families (invite_code) VALUES ('ABC123')"); err != nil {
		t.Fatalf("插入数据: %v", err)
	}

	day := time.Date(2026, 12, 8, 3, 0, 0, 0, time.Local)
	path, err := Snapshot(day)
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	if filepath.Base(path) != "app-20261208.db" {
		t.Fatalf("文件名 = %s，期望 app-20261208.db", filepath.Base(path))
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("快照不存在: %v", err)
	}
	if info.Size() == 0 {
		t.Fatal("快照为空文件")
	}

	// 关键：快照必须能在 WAL 仍在写入的情况下独立打开并读到最新数据
	// （这正是 cp app.db 做不到的事）
	cp, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("打开快照: %v", err)
	}
	defer cp.Close()
	var code string
	if err := cp.QueryRow("SELECT invite_code FROM families").Scan(&code); err != nil {
		t.Fatalf("读快照: %v", err)
	}
	if code != "ABC123" {
		t.Fatalf("快照内容 = %q，期望 ABC123（快照缺失最新写入）", code)
	}

	// 同一天重复调用应当是幂等的：不能再生成一份、也不能把已有快照覆盖成空
	again, err := Snapshot(day)
	if err != nil {
		t.Fatalf("二次 Snapshot: %v", err)
	}
	if again != path {
		t.Fatalf("二次 Snapshot 返回 %s，期望复用 %s", again, path)
	}
	if _, err := os.Stat(path + ".tmp"); !os.IsNotExist(err) {
		t.Fatalf("残留临时文件 %s.tmp", path)
	}
}

func TestPruneKeepsSeven(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "app.db")
	if err := InitDB(dbPath); err != nil {
		t.Fatalf("InitDB: %v", err)
	}
	defer DB.Close()
	if err := InitBackups(dbPath); err != nil {
		t.Fatalf("InitBackups: %v", err)
	}

	// 造 9 个历史快照（内容不重要，轮转只看文件名里的日期）
	base := time.Date(2026, 12, 8, 3, 0, 0, 0, time.Local)
	for i := 1; i <= 9; i++ {
		d := base.AddDate(0, 0, -i)
		if err := os.WriteFile(backupPath(d), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// 非备份命名的文件不能被清理逻辑误删（用户可能自己往里放东西）
	stranger := filepath.Join(backupDir, "manual-copy.db")
	if err := os.WriteFile(stranger, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	if _, err := Snapshot(base); err != nil {
		t.Fatalf("Snapshot: %v", err)
	}

	list := listBackups()
	if len(list) != backupKeep {
		t.Fatalf("保留 %d 份，期望 %d 份", len(list), backupKeep)
	}
	if filepath.Base(list[0]) != "app-20261208.db" {
		t.Fatalf("最新一份 = %s，期望 app-20261208.db", filepath.Base(list[0]))
	}
	if _, err := os.Stat(stranger); err != nil {
		t.Fatalf("非备份文件被误删: %v", err)
	}
}

func TestLatestBackupEmpty(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "app.db")
	if err := InitDB(dbPath); err != nil {
		t.Fatalf("InitDB: %v", err)
	}
	defer DB.Close()
	if err := InitBackups(dbPath); err != nil {
		t.Fatalf("InitBackups: %v", err)
	}

	path, err := LatestBackup()
	if err != nil {
		t.Fatalf("LatestBackup: %v", err)
	}
	if path != "" {
		t.Fatalf("空目录应返回空路径，得到 %s", path)
	}
}
