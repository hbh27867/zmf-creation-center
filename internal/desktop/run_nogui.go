//go:build nogui

package desktop

import (
	"errors"

	"github.com/hbh27867/zmf-creation-center/client/internal/server"
)

// Run is disabled in -tags nogui builds; callers should run `handraw web`.
func Run(string, *server.Server, string, bool) error {
	return errors.New("当前为无界面构建（nogui），请运行 handraw web 启动浏览器工作台")
}
