package kernel

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/gin-contrib/timeout"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/wike2019/wike_core/func/ctl"
	"github.com/wike2019/wike_core/func/rateLimiter"
	"github.com/wike2019/wike_core/utils"
	"go.uber.org/zap"
	"golang.org/x/time/rate"
)

// 优雅关闭中间件
func Reject(god *GCore) gin.HandlerFunc {
	return func(context *gin.Context) {
		if god.Reject {
			context.AbortWithStatusJSON(http.StatusServiceUnavailable, gin.H{"message": "服务暂时关闭", "code": 503})
			return
		}
		context.Next()
	}
}

// 请求追中中间件
func AddTrace() gin.HandlerFunc {
	return func(context *gin.Context) {
		traceId := ""
		traceIdHeader := context.Request.Header.Get("trace_id")
		traceIdQuery := context.Query("trace_id")
		repeatCheck := context.Query("__check__")
		if repeatCheck == "check" && traceIdQuery == "" {
			context.AbortWithStatusJSON(200, gin.H{"message": "非法数据", "code": 200, "trace_id": "0"})
			return
		}
		if traceIdQuery != "" {
			traceId = traceIdQuery
		} else {
			traceId = traceIdHeader
		}
		if traceId == "" {
			traceId = uuid.NewString()
		}
		context.Set("trace_id", traceId)
		context.Next()
	}
}

// 日志中间件
func AccessLog(god *GCore) gin.HandlerFunc {
	return func(ctx *gin.Context) {
		start := time.Now()
		path := ctx.Request.URL.Path
		raw := ctx.Request.URL.RawQuery
		var reqBody []byte
		if ctx.Request.Body != nil {
			var err error
			reqBody, err = io.ReadAll(ctx.Request.Body)
			if err != nil {
				var tooLarge *http.MaxBytesError
				if errors.As(err, &tooLarge) {
					ctl.Error(errors.New("请求体内容太长"), http.StatusRequestEntityTooLarge)
				}
				ctl.Error(errors.New("请求体读取失败"), http.StatusBadRequest)
			}
			ctx.Request.Body = io.NopCloser(bytes.NewBuffer(reqBody))
		}
		ctx.Next()
		latency := time.Now().Sub(start)
		clientIP := ctx.ClientIP()
		method := ctx.Request.Method
		statusCode := ctx.Writer.Status()
		if raw != "" {
			path = path + "?" + raw
		}
		if ctx.Query("log") != "false" {
			god.Zap.Info("接口访问日志",
				zap.String("path", path),
				zap.String("method", method),
				zap.String("http_host", ctx.Request.Host),
				zap.String("ua", ctx.Request.UserAgent()),
				zap.String("remote_addr", ctx.Request.RemoteAddr),
				zap.Int("request_body_size", len(reqBody)),
				zap.Int("status_code", statusCode),
				zap.Int("error_code", ctx.GetInt("error_code")),
				zap.String("error_msg", ctx.GetString("error_msg")),
				zap.String("client_ip", clientIP),
				zap.Duration("latency", latency),
			)
		}

	}
}

// 跨域中间
func CORSMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Writer.Header().Set("Access-Control-Allow-Origin", "*")
		c.Writer.Header().Set("Access-Control-Allow-Credentials", "true")
		c.Writer.Header().Set("Access-Control-Allow-Headers", "Content-Type, Content-Length, Accept-Encoding, X-CSRF-Token, Authorization, accept, origin, Cache-Control, X-Requested-With,token")
		c.Writer.Header().Set("Access-Control-Allow-Methods", "POST, OPTIONS, GET, PUT, DELETE")

		if c.Request.Method == "OPTIONS" {
			c.AbortWithStatus(http.StatusNoContent)
			return
		}

		c.Next()
	}
}

// 异常恢复中间件
func CustomRecover(god *GCore) gin.HandlerFunc {
	return func(c *gin.Context) {
		defer func() {
			if err := recover(); err != nil {
				check, ok := err.(ctl.StatusError)
				if ok {
					god.Zap.Warn("主动抛出的错误", zap.String("path", c.Request.URL.Path), zap.String("error", check.Msg), zap.Int("code", check.Code))
					c.AbortWithStatusJSON(check.Code, gin.H{"msg": check.Msg, "message": check.Msg, "code": check.Code, "trace_id": c.GetString("trace_id")})
					return
				}
				god.Zap.Error("接口错误", zap.String("path", c.Request.URL.Path), zap.String("error", fmt.Sprint(err)))
				c.AbortWithStatusJSON(500, gin.H{"msg": "Internal Server Error", "message": "Internal Server Error", "code": 500, "trace_id": c.GetString("trace_id")})
				return
			}
		}()
		c.Next()
	}
}

// body数据大小限制中间件
func LimitBodySize(maxSize int64) gin.HandlerFunc {
	return limitBodySize(maxSize, nil)
}

// limitBodySize 优先使用 overrides 中按「方法 路由模板」登记的上限
func limitBodySize(defaultSize int64, overrides map[string]int64) gin.HandlerFunc {
	return func(c *gin.Context) {
		maxSize := defaultSize
		if n, ok := overrides[c.Request.Method+" "+c.FullPath()]; ok {
			maxSize = n
		}
		if c.Request.ContentLength > maxSize {
			c.AbortWithStatusJSON(http.StatusRequestEntityTooLarge, gin.H{"code": http.StatusRequestEntityTooLarge, "msg": "请求体内容太长", "error": "请求体内容太长", "trace_id": c.GetString("trace_id")})
			return
		}
		if c.Request.Body != nil {
			c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxSize)
		}
		c.Next()
	}
}

// 超时中间件
func TimeoutMiddleware(duration time.Duration) gin.HandlerFunc {
	return timeout.New(
		timeout.WithTimeout(duration),
		timeout.WithResponse(TimeOutResponse),
	)
}

// 超时响应
func TimeOutResponse(c *gin.Context) {
	c.JSON(http.StatusGatewayTimeout, gin.H{
		"code":     http.StatusGatewayTimeout,
		"msg":      "系统超时了",
		"trace_id": c.GetString("trace_id"),
	})
}

func Root() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Set("role", "root")
	}
}

func RateLimiter(rateLimiterCache rateLimiter.GetLimit, r float64, b int) gin.HandlerFunc {
	return func(c *gin.Context) {
		limiter := rateLimiterCache.GetLimiter(utils.GetClientIP(c), rate.Limit(r), b)
		if limiter.Allow() == false {
			c.AbortWithStatusJSON(http.StatusTooManyRequests, gin.H{
				"code":     http.StatusTooManyRequests,
				"error":    "请求太频繁了",
				"trace_id": c.GetString("trace_id"),
			})
			return
		}
		c.Next()
	}
}
