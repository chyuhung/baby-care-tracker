package database

import (
	"database/sql"
	"log"
	"strings"

	_ "modernc.org/sqlite"
)

var DB *sql.DB

func InitDB(dbPath string) error {
	var err error
	// modernc.org/sqlite 只认 `_pragma=name(value)`，mattn/go-sqlite3 的
	// `_foreign_keys=on&_journal_mode=WAL` 会被**静默忽略**（实测：foreign_keys=0、
	// journal_mode=delete，即外键级联与 WAL 一直没生效）。改回 mattn 风格前先读驱动文档。
	dsn := dbPath + "?_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)"
	DB, err = sql.Open("sqlite", dsn)
	if err != nil {
		return err
	}

	DB.SetMaxOpenConns(1) // SQLite 单线程写入

	if err = DB.Ping(); err != nil {
		return err
	}

	// 断言：pragma 静默失效是排查成本最高的一类问题（外键关掉后孤儿行会悄悄积累），
	// 启动时直接把实际值打出来，异常即告警而不是等数据坏了才发现。
	verifyPragmas()

	if err = createTables(); err != nil {
		return err
	}

	log.Printf("✅ SQLite 数据库已初始化: %s", dbPath)
	return nil
}

// Close 在进程退出前收尾：先 checkpoint 把 -wal 合并回主库再关闭。
//
// 不做这一步也能靠下次启动的自动恢复继续跑，但 -wal 会一直堆着上次的残留；
// 容器被 `docker compose down` 之后，用户可能直接拿走 app.db 做备份 ——
// 没 checkpoint 的 app.db 会缺最后一段写入。
func Close() {
	if DB == nil {
		return
	}
	var busy, logFrames, checkpointed int
	if err := DB.QueryRow("PRAGMA wal_checkpoint(TRUNCATE)").Scan(&busy, &logFrames, &checkpointed); err != nil {
		log.Printf("⚠️ WAL checkpoint 失败: %v", err)
	} else if busy != 0 {
		log.Printf("⚠️ WAL checkpoint 未能完成（有读者占用）: busy=%d", busy)
	}
	if err := DB.Close(); err != nil {
		log.Printf("⚠️ 数据库关闭异常: %v", err)
		return
	}
	log.Println("🔒 数据库已关闭")
}

func verifyPragmas() {
	var fk int
	var jm string
	if err := DB.QueryRow("PRAGMA foreign_keys").Scan(&fk); err == nil && fk != 1 {
		log.Printf("⚠️ 外键未启用（foreign_keys=%d）：ON DELETE CASCADE 不会生效", fk)
	}
	if err := DB.QueryRow("PRAGMA journal_mode").Scan(&jm); err == nil && !strings.EqualFold(jm, "wal") {
		log.Printf("⚠️ WAL 未启用（journal_mode=%s）：读写会互相阻塞", jm)
	}
}

func createTables() error {
	schema := `
	CREATE TABLE IF NOT EXISTS families (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		invite_code TEXT UNIQUE NOT NULL,
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP
	);

	CREATE TABLE IF NOT EXISTS users (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		username TEXT UNIQUE NOT NULL,
		password_hash TEXT NOT NULL,
		family_id INTEGER REFERENCES families(id),
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP
	);

	CREATE TABLE IF NOT EXISTS babies (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		user_id INTEGER NOT NULL,
		name TEXT NOT NULL,
		birth_date DATE NOT NULL,
		gender TEXT DEFAULT '',
		avatar_color TEXT DEFAULT '#F25C8C',
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
		deleted_at DATETIME,
		FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
	);

	CREATE TABLE IF NOT EXISTS feeding_records (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		baby_id INTEGER NOT NULL,
		user_id INTEGER NOT NULL,
		type TEXT NOT NULL,
		duration_minutes INTEGER DEFAULT 0,
		amount_ml INTEGER DEFAULT 0,
		side TEXT DEFAULT '',
		brand TEXT DEFAULT '',
		note TEXT DEFAULT '',
		occurred_at DATETIME NOT NULL,
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
		FOREIGN KEY (baby_id) REFERENCES babies(id) ON DELETE CASCADE,
		FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
	);

	CREATE TABLE IF NOT EXISTS diaper_records (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		baby_id INTEGER NOT NULL,
		user_id INTEGER NOT NULL,
		type TEXT NOT NULL,
		note TEXT DEFAULT '',
		occurred_at DATETIME NOT NULL,
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
		FOREIGN KEY (baby_id) REFERENCES babies(id) ON DELETE CASCADE,
		FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
	);

	CREATE INDEX IF NOT EXISTS idx_babies_user ON babies(user_id);
	CREATE INDEX IF NOT EXISTS idx_feeding_baby ON feeding_records(baby_id);
	CREATE INDEX IF NOT EXISTS idx_feeding_occurred ON feeding_records(occurred_at);
	CREATE INDEX IF NOT EXISTS idx_diaper_baby ON diaper_records(baby_id);
	CREATE INDEX IF NOT EXISTS idx_diaper_occurred ON diaper_records(occurred_at);

	CREATE TABLE IF NOT EXISTS sleep_records (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		baby_id INTEGER NOT NULL,
		user_id INTEGER NOT NULL,
		started_at DATETIME NOT NULL,
		ended_at DATETIME,
		note TEXT DEFAULT '',
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
		FOREIGN KEY (baby_id) REFERENCES babies(id) ON DELETE CASCADE,
		FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
	);

	CREATE TABLE IF NOT EXISTS temperature_records (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		baby_id INTEGER NOT NULL,
		user_id INTEGER NOT NULL,
		temperature REAL NOT NULL,
		location TEXT DEFAULT '',
		note TEXT DEFAULT '',
		occurred_at DATETIME NOT NULL,
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
		FOREIGN KEY (baby_id) REFERENCES babies(id) ON DELETE CASCADE,
		FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
	);

	CREATE TABLE IF NOT EXISTS outdoor_records (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		baby_id INTEGER NOT NULL,
		user_id INTEGER NOT NULL,
		started_at DATETIME NOT NULL,
		ended_at DATETIME,
		note TEXT DEFAULT '',
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
		FOREIGN KEY (baby_id) REFERENCES babies(id) ON DELETE CASCADE,
		FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
	);

	CREATE TABLE IF NOT EXISTS supplement_records (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		baby_id INTEGER NOT NULL,
		user_id INTEGER NOT NULL,
		name TEXT NOT NULL,
		dosage_value REAL DEFAULT 0,
		dosage_unit TEXT DEFAULT '',
		note TEXT DEFAULT '',
		occurred_at DATETIME NOT NULL,
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
		FOREIGN KEY (baby_id) REFERENCES babies(id) ON DELETE CASCADE,
		FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
	);

	CREATE INDEX IF NOT EXISTS idx_sleep_baby ON sleep_records(baby_id);
	CREATE INDEX IF NOT EXISTS idx_sleep_started ON sleep_records(started_at);
	CREATE INDEX IF NOT EXISTS idx_temperature_baby ON temperature_records(baby_id);
	CREATE INDEX IF NOT EXISTS idx_temperature_occurred ON temperature_records(occurred_at);
	CREATE INDEX IF NOT EXISTS idx_outdoor_baby ON outdoor_records(baby_id);
	CREATE INDEX IF NOT EXISTS idx_outdoor_started ON outdoor_records(started_at);
	CREATE INDEX IF NOT EXISTS idx_supplement_baby ON supplement_records(baby_id);
	CREATE INDEX IF NOT EXISTS idx_supplement_occurred ON supplement_records(occurred_at);

	CREATE TABLE IF NOT EXISTS growth_records (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		baby_id INTEGER NOT NULL,
		user_id INTEGER NOT NULL,
		measured_at DATE NOT NULL,
		weight_kg REAL DEFAULT 0,
		height_cm REAL DEFAULT 0,
		head_cm REAL DEFAULT 0,
		note TEXT DEFAULT '',
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
		FOREIGN KEY (baby_id) REFERENCES babies(id) ON DELETE CASCADE,
		FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
	);

	CREATE INDEX IF NOT EXISTS idx_growth_baby ON growth_records(baby_id);
	CREATE INDEX IF NOT EXISTS idx_growth_measured ON growth_records(measured_at);
	`

	_, err := DB.Exec(schema)
	if err != nil {
		return err
	}

	// Migration: add family_id column if it doesn't exist (for existing databases)
	DB.Exec("ALTER TABLE users ADD COLUMN family_id INTEGER REFERENCES families(id)")

	// Migration: add deleted_at for soft-delete (existing databases)
	DB.Exec("ALTER TABLE babies ADD COLUMN deleted_at DATETIME")

	return nil
}
