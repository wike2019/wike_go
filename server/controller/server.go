package controller

import (
	"os"
	"path/filepath"

	"github.com/gin-gonic/gin"
	"github.com/wike2019/wike_core/func/ctl"
	metrics "github.com/wike2019/wike_core/func/os"
	"github.com/wike2019/wike_core/kernel"
)

type ServerController struct {
	ctl.Controller
}

func NewServerController() *ServerController {
	return &ServerController{}
}

func (m *ServerController) Path() string {
	return "/api/v1/server"
}

func (m *ServerController) GroupName() string {
	return "服务器状态"
}

func (m *ServerController) Build(r *kernel.Router, _ *kernel.GCore) {
	r.GET("/state", "获取服务器状态", m.state)
}

func (m *ServerController) state(c *gin.Context) {
	r := m.SetContext(c)
	cpu, err := metrics.InitCPU()
	ctl.Error(err, 500)
	ram, err := metrics.InitRAM()
	ctl.Error(err, 500)
	disk, err := metrics.InitDisk(diskRoot())
	ctl.Error(err, 500)
	r.OK(metrics.Server{Os: metrics.InitOS(), Cpu: cpu, Ram: ram, Disk: disk})
}

// diskRoot 返回服务运行目录所在磁盘的根路径，Windows 下为盘符根目录
func diskRoot() string {
	wd, err := os.Getwd()
	if err != nil {
		return string(filepath.Separator)
	}
	return filepath.VolumeName(wd) + string(filepath.Separator)
}
