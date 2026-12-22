package mcp

import (
	"context"
	"strings"

	"github.com/xingyu/engine/internal/doc"
	"github.com/xingyu/engine/internal/domain"
	"github.com/xingyu/engine/internal/guomi"
)

// openDocForRead applies the MCP E2EE read contract to a document before returning content:
//   - E2EE doc + matching private key -> opens the SM2/SM4 envelope in memory
//   - E2EE doc + wrong key -> [E2EE_KEY_MISMATCH] placeholder
//   - E2EE doc + no key -> [E2EE_LOCKED] placeholder
//   - plaintext doc with vault blocks + key -> decrypts vault blocks when revealVaults is enabled
//
// It returns the (possibly copied) document plus the resolved private key hex.
func (s *Server) openDocForRead(ctx context.Context, pc *domain.PrincipalContext, d *doc.Document, explicitKey string, revealVaults *bool) (*doc.Document, string) {
	privHex, _ := s.ResolveMCPPrivateKey(ctx, pc, explicitKey)
	return s.openDocForReadWithKey(d, privHex, revealVaults), privHex
}

// openDocForReadWithKey applies the E2EE/vault read contract using an already-resolved private
// key, so batch readers resolve the key once instead of once per document.
func (s *Server) openDocForReadWithKey(d *doc.Document, privHex string, revealVaults *bool) *doc.Document {
	if d.E2EEEnabled {
		if privHex != "" {
			if opened, decErr := guomi.OpenDocEnvelope(d.ContentMarkdown, privHex); decErr == nil {
				copyDoc := *d
				copyDoc.Title = opened.Title
				copyDoc.Summary = opened.Summary
				copyDoc.Tags = opened.Tags
				copyDoc.ContentMarkdown = opened.ContentMarkdown
				d = &copyDoc
			} else {
				copyDoc := *d
				copyDoc.ContentMarkdown = "[E2EE_KEY_MISMATCH: 当前提供的私钥与该私密文档的密钥不匹配。]"
				d = &copyDoc
			}
		} else {
			copyDoc := *d
			copyDoc.Summary = ""
			copyDoc.ContentMarkdown = "[E2EE_LOCKED: 该文档为端到端加密私密文档。可选择：(1) 调用时传入 private_key 参数，(2) 在本地环境变量 XINGYU_E2EE_PRIVATE_KEY / 请求头 X-Xingyu-E2EE-Key 配置私钥，或 (3) 在工作台「设置 → 安全密钥」开启云端 MCP 临时只读解锁。]"
			d = &copyDoc
		}
	}
	reveal := privHex != ""
	if revealVaults != nil {
		reveal = *revealVaults
	}
	if reveal && privHex != "" && !strings.HasPrefix(d.ContentMarkdown, "[E2EE_") {
		if decryptedMD, cnt := guomi.DecryptMarkdownVaults(d.ContentMarkdown, privHex); cnt > 0 {
			copyDoc := *d
			copyDoc.ContentMarkdown = decryptedMD
			d = &copyDoc
		}
	}
	return d
}
