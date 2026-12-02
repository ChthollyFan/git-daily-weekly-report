//go:build windows

package store

import (
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/windows"
)

// ErrNoAPIKey 表示本机还没有保存过密钥。
var ErrNoAPIKey = errors.New("尚未保存 API Key")

// cryptProtectUIFORBIDDEN 让 DPAPI 在需要交互时直接失败，绝不弹窗。
const cryptProtectUIFORBIDDEN = 0x1

var (
	crypt32            = windows.NewLazySystemDLL("crypt32.dll")
	procCryptProtect   = crypt32.NewProc("CryptProtectData")
	procCryptUnprotect = crypt32.NewProc("CryptUnprotectData")
	kernel32           = windows.NewLazySystemDLL("kernel32.dll")
	procLocalFree      = kernel32.NewProc("LocalFree")
)

// dataBlob 对应 Win32 的 DATA_BLOB 结构。
type dataBlob struct {
	cbData uint32
	pbData *byte
}

/**
 * @brief 把字节切片包装成 DATA_BLOB，不复制内存
 * @param d 原始数据
 * @return 指向同一块内存的 blob
 */
func newBlob(d []byte) *dataBlob {
	if len(d) == 0 {
		return &dataBlob{}
	}
	return &dataBlob{cbData: uint32(len(d)), pbData: &d[0]}
}

/**
 * @brief 复制 blob 内容成 Go 字节切片
 * @return 新的字节切片
 */
func (b *dataBlob) bytes() []byte {
	out := make([]byte, b.cbData)
	if b.cbData > 0 && b.pbData != nil {
		copy(out, unsafe.Slice(b.pbData, b.cbData))
	}
	return out
}

// secretsPath 返回密钥文件路径。
func (s *Store) secretsPath() string { return filepath.Join(s.root, "secrets.json") }

// SaveAPIKey 用当前用户的 DPAPI 加密后落盘，换用户或换机器都解不开。
func (s *Store) SaveAPIKey(key string) error {
	plain := []byte(key)
	in := newBlob(plain)
	var out dataBlob
	ret, _, err := procCryptProtect.Call(
		uintptr(unsafe.Pointer(in)), 0, 0, 0, 0,
		cryptProtectUIFORBIDDEN,
		uintptr(unsafe.Pointer(&out)),
	)
	if ret == 0 {
		return err
	}
	defer procLocalFree.Call(uintptr(unsafe.Pointer(out.pbData)))

	payload := map[string]string{"apiKeyEnc": base64.StdEncoding.EncodeToString(out.bytes())}
	return writeJSON(s.secretsPath(), payload)
}

// HasAPIKey 判断本机是否存有能解开的密钥。
func (s *Store) HasAPIKey() bool {
	_, err := s.LoadAPIKey()
	return err == nil
}

// LoadAPIKey 读回并解密；文件缺失或解密失败分别返回不同错误。
func (s *Store) LoadAPIKey() (string, error) {
	var payload map[string]string
	if err := readJSON(s.secretsPath(), &payload); err != nil {
		if os.IsNotExist(err) {
			return "", ErrNoAPIKey
		}
		return "", err
	}
	encoded := payload["apiKeyEnc"]
	if encoded == "" {
		return "", ErrNoAPIKey
	}
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return "", errors.New("密钥无法解密，请重新填写")
	}

	in := newBlob(raw)
	var out dataBlob
	ret, _, _ := procCryptUnprotect.Call(
		uintptr(unsafe.Pointer(in)), 0, 0, 0, 0,
		cryptProtectUIFORBIDDEN,
		uintptr(unsafe.Pointer(&out)),
	)
	if ret == 0 {
		return "", errors.New("密钥无法解密，请重新填写")
	}
	defer procLocalFree.Call(uintptr(unsafe.Pointer(out.pbData)))
	return string(out.bytes()), nil
}
