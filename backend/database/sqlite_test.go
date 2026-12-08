package database

import (
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"

	_ "modernc.org/sqlite"
)

// 回归测试：DSN 参数必须真的生效。
// 历史事故——写成 mattn/go-sqlite3 的 `_foreign_keys=on&_journal_mode=WAL` 后，
// modernc 静默忽略全部参数，外键与 WAL 长期是关的，而一切功能"看起来正常"。
func TestInitDBPragmas(t *testing.T) {
	path := filepath.Join(t.TempDir(), "init.db")
	if err := InitDB(path); err != nil {
		t.Fatalf("InitDB: %v", err)
	}
	defer DB.Close()

	var fk int
	if err := DB.QueryRow("PRAGMA foreign_keys").Scan(&fk); err != nil {
		t.Fatalf("读 foreign_keys: %v", err)
	}
	if fk != 1 {
		t.Fatalf("foreign_keys = %d，期望 1（DSN pragma 未生效）", fk)
	}

	var jm string
	if err := DB.QueryRow("PRAGMA journal_mode").Scan(&jm); err != nil {
		t.Fatalf("读 journal_mode: %v", err)
	}
	if !strings.EqualFold(jm, "wal") {
		t.Fatalf("journal_mode = %q，期望 wal", jm)
	}

	// 外键必须真的拦得住：否则级联删除只是幻觉
	if _, err := DB.Exec("INSERT INTO babies (user_id, name, birth_date) VALUES (999, '孤儿', '2026-01-01')"); err == nil {
		t.Fatal("外键未拦截不存在的 user_id，约束没有生效")
	}
}

// 守护的不变量：进程正常退出后，**单个 app.db 文件**必须自包含。
// 用户手工备份 / 换机时的真实动作就是拷走这一个文件，-wal 不会被带走。
// （实测：不显式 checkpoint 时，SQLite 在最后一个连接正常关闭时也会自动做一次，
// 所以本用例不能替代对 Close() 的覆盖，它守的是最终结果 —— 若将来改了连接池
// 上限、开了 persistent WAL，或关库前还有活连接，这里会红。）
func TestCloseLeavesSelfContainedDB(t *testing.T) {
	src := filepath.Join(t.TempDir(), "app.db")
	if err := InitDB(src); err != nil {
		t.Fatalf("InitDB: %v", err)
	}
	if _, err := DB.Exec("INSERT INTO families (invite_code) VALUES ('WALTEST')"); err != nil {
		t.Fatalf("插入数据: %v", err)
	}
	Close() // 之后不能再 DB.Close()

	data, err := os.ReadFile(src)
	if err != nil {
		t.Fatalf("读主库文件: %v", err)
	}
	// 只带走 app.db，不带 -wal / -shm
	copyPath := filepath.Join(t.TempDir(), "copied.db")
	if err := os.WriteFile(copyPath, data, 0o644); err != nil {
		t.Fatal(err)
	}

	cp, err := sql.Open("sqlite", copyPath)
	if err != nil {
		t.Fatalf("打开副本: %v", err)
	}
	defer cp.Close()
	var code string
	if err := cp.QueryRow("SELECT invite_code FROM families").Scan(&code); err != nil {
		t.Fatalf("单独拷走 app.db 后读不到数据（关闭时未 checkpoint）: %v", err)
	}
	if code != "WALTEST" {
		t.Fatalf("读到 %q，期望 WALTEST", code)
	}
}
