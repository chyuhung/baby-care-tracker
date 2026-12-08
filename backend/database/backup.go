package database

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	backupKeep     = 7         // 保留最近 7 天
	backupInterval = time.Hour // 每小时检查一次「今天备份了没」
	backupPrefix   = "app-"
	backupSuffix   = ".db"
	backupDateFmt  = "20060102"
)

var (
	backupDir string
	backupMu  sync.Mutex // 定时任务与手动下载可能同时触发，同一天只允许一个写入者
)

// InitBackups 在数据库同级的 backups/ 下建立备份目录（随 /app/data 数据卷一起持久化）。
func InitBackups(dbPath string) error {
	dir := filepath.Join(filepath.Dir(dbPath), "backups")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	backupDir = dir
	return nil
}

// BackupDir 返回备份目录，未初始化时为空串。
func BackupDir() string { return backupDir }

func backupPath(day time.Time) string {
	return filepath.Join(backupDir, backupPrefix+day.Format(backupDateFmt)+backupSuffix)
}

// Snapshot 生成 now 当天的库快照（已存在则直接返回），并轮转旧文件。
//
// 用 VACUUM INTO 而不是 cp/copy：WAL 模式下主库文件与 -wal 分离，直接复制会漏掉
// 最近写入甚至复制到撕裂页；VACUUM INTO 是 SQLite 官方的在线快照，在单个读事务里
// 产出一致性副本，期间不阻塞其他读。
func Snapshot(now time.Time) (string, error) {
	if backupDir == "" {
		return "", fmt.Errorf("备份目录未初始化")
	}
	backupMu.Lock()
	defer backupMu.Unlock()

	final := backupPath(now)
	if info, err := os.Stat(final); err == nil && info.Size() > 0 {
		return final, nil // 今天已有
	}

	// VACUUM INTO 要求目标不存在。先写 .tmp 再原子改名，
	// 避免进程在写入中途被杀、留下半截文件被下次启动当成有效备份。
	tmp := final + ".tmp"
	_ = os.Remove(tmp)
	if _, err := DB.Exec(`VACUUM INTO ?`, tmp); err != nil {
		_ = os.Remove(tmp)
		return "", fmt.Errorf("VACUUM INTO 失败: %w", err)
	}
	if err := os.Rename(tmp, final); err != nil {
		_ = os.Remove(tmp)
		return "", fmt.Errorf("重命名备份失败: %w", err)
	}

	pruneOld()
	log.Printf("🗄️ 数据库快照完成: %s", filepath.Base(final))
	return final, nil
}

// listBackups 返回已有快照的完整路径，按日期倒序（最新在前）。
func listBackups() []string {
	entries, err := os.ReadDir(backupDir)
	if err != nil {
		return nil
	}
	var days []string
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasPrefix(name, backupPrefix) || !strings.HasSuffix(name, backupSuffix) {
			continue
		}
		mid := strings.TrimSuffix(strings.TrimPrefix(name, backupPrefix), backupSuffix)
		if _, err := time.Parse(backupDateFmt, mid); err != nil {
			continue // 只认 app-YYYYMMDD.db，别碰用户手动放进来的文件
		}
		days = append(days, mid)
	}
	sort.Sort(sort.Reverse(sort.StringSlice(days)))
	paths := make([]string, len(days))
	for i, d := range days {
		paths[i] = filepath.Join(backupDir, backupPrefix+d+backupSuffix)
	}
	return paths
}

// LatestBackup 返回最近一份快照路径，没有则空串。
func LatestBackup() (string, error) {
	if backupDir == "" {
		return "", fmt.Errorf("备份目录未初始化")
	}
	list := listBackups()
	if len(list) == 0 {
		return "", nil
	}
	return list[0], nil
}

// pruneOld 只保留最近 backupKeep 份。按文件名排序即可 —— YYYYMMDD 字典序等于时间序。
func pruneOld() {
	list := listBackups()
	if len(list) <= backupKeep {
		return
	}
	for _, p := range list[backupKeep:] {
		if err := os.Remove(p); err != nil {
			log.Printf("⚠️ 清理旧备份失败 %s: %v", filepath.Base(p), err)
			continue
		}
		log.Printf("🧹 清理旧备份: %s", filepath.Base(p))
	}
}

// StartDailyBackup 启动后台快照任务：启动即补一次，之后每小时检查。
//
// 用「每小时检查今天有没有」而不是「每 24 小时定时」：容器重启、改时区、宿主机休眠
// 都不会让当天的备份漏掉或重复；没到点时的开销只有一次 stat。
func StartDailyBackup() {
	if backupDir == "" {
		log.Println("⚠️ 备份未启用：备份目录未初始化")
		return
	}
	go func() {
		run := func() {
			if _, err := Snapshot(time.Now()); err != nil {
				// 备份失败绝不拖垮服务：数据还在库里，只是少了份副本
				log.Printf("⚠️ 数据库快照失败（服务不受影响）: %v", err)
			}
		}
		run()
		t := time.NewTicker(backupInterval)
		defer t.Stop()
		for range t.C {
			run()
		}
	}()
}
