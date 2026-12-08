package handlers

import (
	"net/http"
	"path/filepath"
	"time"

	"baby-care-tracker/database"

	"github.com/gin-gonic/gin"
)

// DownloadBackup 下载最近一份数据库快照（整库副本，用于换机 / 迁移 / 灾难恢复）。
//
// 与「导出数据」（CSV/PDF，只含记录文案、给医生看）不同，这里是可直接替换
// app.db 使用的二进制快照，含账号与全部记录。仅登录用户可取。
func DownloadBackup(c *gin.Context) {
	path, err := database.LatestBackup()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "备份不可用"})
		return
	}
	if path == "" {
		// 新部署还没到首个整点检查：现场生成一份
		path, err = database.Snapshot(time.Now())
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "生成备份失败"})
			return
		}
	}

	// 文件名完全由服务端按日期生成，不含任何用户输入，不存在路径穿越。
	c.Header("Cache-Control", "no-store")
	c.FileAttachment(path, filepath.Base(path))
}
