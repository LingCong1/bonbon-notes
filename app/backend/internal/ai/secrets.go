package ai

import (
	"errors"
	"fmt"

	"github.com/egoist/mygo"
)

// 密钥只在系统凭据库，键名 ai-model-<配置 id>；凭据管理器里的条目是 <应用标识>/ai-model-<id>。
// mygo dev 下应用标识带 .dev，开发版和安装版互不可见。
const keyPrefix = "ai-model-"

// 三个变量测试可替换；正常构建指向系统凭据库，和 service/settings.go 的 openExternal 同一写法。
var (
	secretSet    = mygo.Secrets.Set
	secretGet    = mygo.Secrets.Get
	secretDelete = mygo.Secrets.Delete
)

// storeKey 写入 id 的密钥。形状和长度在 SaveConfig 入口把关：存进去再用不了，不如当场拒。
func storeKey(id, key string) error {
	if err := secretSet(keyPrefix+id, []byte(key)); err != nil {
		return fmt.Errorf("%w: %w", ErrSecretStore, err)
	}
	return nil
}

// loadKey 取 id 的密钥。配置说有、库里没有，是要重填密钥；别的失败是凭据库的问题。
func loadKey(id string) (string, error) {
	v, err := secretGet(keyPrefix + id)
	if errors.Is(err, mygo.ErrSecretNotFound) {
		return "", ErrKeyRequired
	}
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrSecretStore, err)
	}
	return string(v), nil
}

// dropKey 删掉 id 的密钥。删一个不存在的键在 mygo 里不是错误。
func dropKey(id string) error {
	if err := secretDelete(keyPrefix + id); err != nil {
		return fmt.Errorf("%w: %w", ErrSecretStore, err)
	}
	return nil
}
