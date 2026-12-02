//go:build !windows

package store

import "errors"

// ErrNoAPIKey 在非 Windows 平台恒为不支持。
var ErrNoAPIKey = errors.New("当前平台不支持 DPAPI")

// SaveAPIKey 在非 Windows 平台直接返回不支持。
func (s *Store) SaveAPIKey(key string) error { return ErrNoAPIKey }

// LoadAPIKey 在非 Windows 平台直接返回不支持。
func (s *Store) LoadAPIKey() (string, error) { return "", ErrNoAPIKey }

// HasAPIKey 在非 Windows 平台恒为 false。
func (s *Store) HasAPIKey() bool { return false }
