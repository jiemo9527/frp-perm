package lan

import (
	"net"
	"strings"
)

func eventIP(addr string) string {
	ip, _, err := net.SplitHostPort(addr)
	if err != nil {
		return ""
	}
	return ip
}

// Deliberately exclude free text, credentials, complete edits, and request/response bodies.
func (g *Gate) recordEdit(e Edit) {
	detail := map[string]string{
		"add": "添加设备", "remove": "删除设备", "device": "修改备注", "rename": "修改备注", "promote": "设为管理端", "demote": "降为被控端", "disable": "停用设备", "enable": "启用设备", "kick": "断开设备", "resetidentity": "重置设备身份", "config": "编辑连接配置", "resetconfig": "恢复连接配置", "settings": "修改接入地址", "networks": "修改管理网段", "service": "添加服务", "update": "修改服务", "drop": "移除服务", "pause": "暂停服务", "resume": "恢复服务", "grant": "放行访问", "revoke": "撤销访问", "address": "修改独立地址", "pool": "修改地址池与随机端口范围", "organize": "修改分组或收藏",
	}[e.Op]
	if detail == "" {
		return
	}
	target := "系统设置"
	switch e.Op {
	case "grant", "revoke":
		target = e.From + " → " + e.Target
	case "pool", "networks", "settings":
	default:
		target = e.ID
		switch e.Op {
		case "service", "update", "drop", "pause", "resume":
			if e.Service != "" {
				target += "." + e.Service
			}
		}
	}
	g.recordEvent("edit", eventIP(e.source), strings.TrimSpace(target), detail)
}
