package main

import (
	"fmt"
	"strings"
	"time"
)

const formStops = "KQtulrvdoaj"
const serviceStops = "pZgcmskiwf"

var messages = map[byte]string{
	'n': "直连接口不可用或缺少本机参数，转入网页认证",
	'x': "HTTPS 门户接口返回成功，正在复查外网",
	'q': "门户拒绝认证或要求额外验证，已暂停自动提交，请手动核对",
	'z': "接口提交后结果未知，已停止重复提交，请手动核对",
	'y': "已通过当前门户会话提交上网服务，正在复查外网",
	'P': "已开始检查网络", 'N': "外网检测正常，无需登录", 'J': "复查后已确认扬大入口", 'U': "未确认扬大入口，已停止内嵌认证。请检查网络或手动触发网页跳转",
	'B': "已请求默认浏览器处理认证", 'A': "正在启动内嵌认证", 'W': "WebView2 就绪，等待网页跳转",
	'S': "到达统一身份认证页", 'L': "正在等待登录表单就绪，最长 45 秒", 'C': "未读取到有效凭据，请重新设置账号密码",
	'G': "上次认证未确认成功，已阻止再次填入。请核对并重新保存凭据",
	'V': "到达选服地址，已请求检查服务选项", 'R': "再次进入登录页，已停止自动提交，请检查账号或额外验证",
	'H': "智能模式已显示窗口，请查看页面提示", 'F': "认证窗口启动异常，请检查 WebView2 运行环境", 'E': "认证窗口已关闭或超时",
	'T': "正在复查外网连接", 'O': "两个外网检测均正常，连接已恢复",
	'K': "认证页有验证码或登录提示，请在学校页面手动处理",
	'Q': "提交地址或表单归属未通过核对，已停止自动登录",
	't': "等待 45 秒仍未识别出可用的统一认证密码框",
	'u': "无法唯一识别学工号输入框，请核对登录方式",
	'l': "未识别到唯一的登录按钮，请手动操作",
	'r': "登录表单刷新或输入被清空，已停止自动操作",
	'v': "检测到已有内容或手动输入，已停止自动操作",
	'd': "登录按钮仍不可用，请查看页面提示",
	'o': "登录站点或协议已变化，已停止自动填写",
	'a': "已离开扬大登录页面，已停止自动填写",
	'j': "认证回跳目标或关键参数已变化，已停止自动填写",
	'Y': "已点击统一认证登录，等待回跳",
	'p': "等待 45 秒仍未识别校园网选服页，请查看页面提示",
	'g': "选服地址或设备参数已变化，已停止连接",
	'c': "已确认目标服务，未识别出连接按钮，请手动点「连接」",
	'm': "页面上有多个连接按钮，请手动确认",
	's': "未识别到唯一的服务下拉框，请手动选择上网服务",
	'k': "门户要求验证或限制频率，请手动核对",
	'i': "已选择服务，连接按钮仍未就绪",
	'w': "无法记录本次点击状态，为避免重复连接已暂停",
	'f': "检测到嵌入页面，未找到可安全操作的选服表单",
	'Z': "未能确认所选上网服务，已停止点击，请核对下拉选项",
	'b': "已确认目标服务并点击连接，等待外网复查",
	'e': "认证页交互未完成，请切换调试模式查看页面",
	'X': "外网尚未恢复，请检查网络或使用调试模式重试", 'I': "停留在身份认证阶段，请检查表单、账号或验证提示",
	'D': "选服后未确认外网可用，请检查服务选项及套餐权限", 'M': "未识别到预期页面，请在调试模式核对跳转",
}
var modes = map[string]string{"smart": "智能", "silent": "静默", "debug": "调试"}
var attempt uint64

type Event struct{ At, Text string }

func resetTrace(mode string) {
	attempt++
	state.Steps = nil
	state.Mode = modes[mode]
	if state.Mode == "" {
		state.Mode = "浏览器"
	}
	traceStep('P')
}
func traceStep(k byte) {
	s, ok := messages[k]
	if !ok {
		return
	}
	if n := len(state.Steps); n > 0 && state.Steps[n-1].Text == s {
		return
	}
	state.Steps = append(state.Steps, Event{time.Now().Format("15:04:05"), s})
	if len(state.Steps) > 32 {
		state.Steps = state.Steps[1:]
	}
}
func failure() byte {
	for i := len(state.Steps) - 1; i >= 0; i-- {
		for _, k := range []byte("CGFRebyVYLSWxqz" + formStops + serviceStops) {
			if state.Steps[i].Text == messages[k] {
				switch k {
				case 'b', 'y', 'V', 'x':
					return 'D'
				case 'Y', 'L', 'S':
					return 'I'
				case 'W':
					return 'M'
				}
				return k
			}
		}
	}
	return 'X'
}
func authFault(k byte) string {
	switch k {
	case 'q':
		return "认证被拒"
	case 'K', 'k':
		return "需要验证"
	case 'C', 'G', 'R', 'v':
		return "凭据待核对"
	case 'z':
		return "提交结果未知"
	case 'D':
		return "认证后未联网"
	case 'F':
		return "认证窗口异常"
	case 'o', 'a', 'j', 'Q':
		return "认证地址异常"
	}
	if strings.IndexByte(serviceStops, k) >= 0 {
		return "选服异常"
	}
	return "认证未完成"
}
func authReport() string {
	var b strings.Builder
	fmt.Fprintln(&b, "CampusLink 0.9.19 · 认证诊断（仅本次运行）")
	if state.Environment != "" {
		fmt.Fprintln(&b, "网络环境", state.Environment)
	}
	if state.Fault != "" {
		fmt.Fprintln(&b, "当前分类", state.Fault)
	}
	if state.Recovery != "" {
		fmt.Fprintln(&b, "最近处理", state.Recovery)
	}
	if len(state.Steps) == 0 {
		fmt.Fprintln(&b, "尚无认证记录")
		return b.String()
	}
	fmt.Fprintln(&b, "模式", state.Mode)
	for _, e := range state.Steps {
		fmt.Fprintln(&b, e.At, e.Text)
	}
	return b.String()
}
func receive(id uint64, k byte) {
	mu.Lock()
	defer mu.Unlock()
	if id == attempt && state.Waiting && strings.IndexByte("WSLCGVRHFYbey"+formStops+serviceStops, k) >= 0 {
		traceStep(k)
	}
}
