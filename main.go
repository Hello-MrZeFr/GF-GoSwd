package main

import (
	"bufio"
	"crypto/rand"
	"encoding/hex"
	"log"
	"net/http"
	"os"
	"strings"
	"sync"

	"github.com/BurntSushi/toml"
	"github.com/gin-gonic/gin"
	"github.com/kirklin/go-swd"
)

// ========== 配置结构 ==========
type Config struct {
	Server struct {
		Port string `toml:"port"`
	} `toml:"server"`
	Security struct {
		Token string `toml:"token"`
	} `toml:"security"`
}

var (
	appConfig Config
	swdEngine *swd.Engine
)

func generateRandomToken() string {
	bytes := make([]byte, 32)
	if _, err := rand.Read(bytes); err != nil {
		log.Fatalf("生成随机 Token 失败: %v", err)
	}
	return hex.EncodeToString(bytes)
}

func initConfig() {
	configFile := "config.toml"
	isNewConfig := false

	if _, err := os.Stat(configFile); os.IsNotExist(err) {
		isNewConfig = true
	}

	if !isNewConfig {
		if _, err := toml.DecodeFile(configFile, &appConfig); err != nil {
			isNewConfig = true
		}
	}

	if isNewConfig || appConfig.Security.Token == "" {
		appConfig.Server.Port = ":8080"
		appConfig.Security.Token = generateRandomToken()

		f, err := os.Create(configFile)
		if err != nil {
			log.Fatalf("无法创建配置文件: %v", err)
		}
		defer f.Close()

		encoder := toml.NewEncoder(f)
		if err := encoder.Encode(appConfig); err != nil {
			log.Fatalf("写入配置文件失败: %v", err)
		}
		log.Println("✅ 已自动创建/更新 config.toml 并写入新 Token")
	}
	
	if appConfig.Server.Port == "" {
		appConfig.Server.Port = ":8080"
	}
}

func initSWD() {
	var err error
	swdEngine, err = swd.New()
	if err != nil {
		log.Fatalf("初始化 go-swd 失败: %v", err)
	}

	txtFile := "custom_words.txt"
	file, err := os.Open(txtFile)
	if err != nil {
		if !os.IsNotExist(err) {
			log.Printf("⚠️ 打开 %s 失败: %v", txtFile, err)
		}
	} else {
		defer file.Close()
		scanner := bufio.NewScanner(file)
		count := 0
		for scanner.Scan() {
			word := strings.TrimSpace(scanner.Text())
			if word == "" || strings.HasPrefix(word, "#") {
				continue
			}
			swdEngine.AddWords(map[string]swd.Category{word: swd.Inappropriate})
			count++
		}
		if count > 0 {
			log.Printf("✅ 成功加载 %d 个自定义敏感词", count)
		}
	}
}

func authMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		authHeader := c.GetHeader("Authorization")
		if authHeader == "" || !strings.HasPrefix(authHeader, "Bearer ") {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "需要 Bearer Token"})
			return
		}
		if strings.TrimPrefix(authHeader, "Bearer ") != appConfig.Security.Token {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "无效的 Token"})
			return
		}
		c.Next()
	}
}

// ========== 协议数据结构 ==========
type ReqItem struct {
	Key  string `json:"key" binding:"required"`
	Text string `json:"text"`
}

type RespItem struct {
	Key      string `json:"key"`
	Decision string `json:"decision"`
	Reason   string `json:"reason,omitempty"`
}

// 核心检测逻辑
func handleModerate(c *gin.Context) {
	var reqItems []ReqItem
	if err := c.ShouldBindJSON(&reqItems); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请求体格式错误"})
		return
	}

	respItems := make([]RespItem, len(reqItems))
	var wg sync.WaitGroup

	for i, item := range reqItems {
		wg.Add(1)
		go func(idx int, req ReqItem) {
			defer wg.Done()

			res := RespItem{Key: req.Key, Decision: "pass"}
			isSensitive := false
			var reasons []string

			// 1. 基础 Check
			checkResult := swdEngine.Check(req.Text)
			if suggestion := checkResult.Suggestion(); suggestion == "block" || suggestion == "review" {
				isSensitive = true
				// 【修正点】使用 checkResult.Categories 获取一级分类并转为中文
				// Categories 是一个 Category 类型（位掩码），直接调用 String() 即可
				if checkResult.Categories != 0 {
					reasons = append(reasons, checkResult.Categories.String())
				} else if checkResult.Label != 0 {
					// 兜底：如果 Categories 没值但 Label 有值，通过 Label 拿分类
					reasons = append(reasons, checkResult.Label.Category().String())
				}
			}

			// 2. MatchAll 补充检测（确保自定义词库也能被捕获）
			matches := swdEngine.MatchAll(req.Text)
			for _, m := range matches {
				if m.Category&swd.Inappropriate != 0 || m.Category == swd.Inappropriate {
					isSensitive = true
					reasons = append(reasons, m.Category.String())
				}
			}

			if isSensitive {
				res.Decision = "sensitive"
				uniqueReasons := unique(reasons)
				if len(uniqueReasons) > 0 {
					res.Reason = strings.Join(uniqueReasons, ",")
				} else {
					res.Reason = "违规"
				}
			}

			respItems[idx] = res
		}(i, item)
	}

	wg.Wait()
	c.JSON(http.StatusOK, respItems)
}

func unique(s []string) []string {
	keys := make(map[string]bool)
	list := []string{}
	for _, entry := range s {
		if _, value := keys[entry]; !value {
			keys[entry] = true
			list = append(list, entry)
		}
	}
	return list
}

func main() {
	initConfig()
	initSWD()

	gin.SetMode(gin.ReleaseMode)
	r := gin.New()
	r.Use(gin.Recovery())

	api := r.Group("/api/v1")
	api.Use(authMiddleware())
	{
		api.POST("/moderate", handleModerate)
	}

	log.Printf("🚀 服务启动在 %s", appConfig.Server.Port)
	log.Printf("🔑 当前 Token: %s", appConfig.Security.Token)
	
	if err := r.Run(appConfig.Server.Port); err != nil {
		log.Fatalf("服务启动失败: %v", err)
	}
}