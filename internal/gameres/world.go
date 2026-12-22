// SPDX-License-Identifier: GPL-3.0-or-later
package gameres

import (
	"archive/zip"
	"bytes"
	"compress/zlib"
	"crypto/aes"
	"crypto/cipher"
	"encoding/binary"
	"io"
	"strings"
)

// WorldAppID 标识国际服 Windows 资源渠道。
const WorldAppID = "3000001"

// ParseWorldDelivery 解码国际服正式版的公开资源清单并与分支头校验。
// 全量安装只使用资源列表，差分成员留在压缩包中。
func ParseWorldDelivery(cfg Config, data []byte) (ResList, error) {
	if len(data) > maxManifestZIPBytes {
		return ResList{}, ErrTooLarge
	}
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil || len(z.File) == 0 || len(z.File) > 2 {
		return ResList{}, ErrContainer
	}
	var res *zip.File
	hasDiff := false
	for _, f := range z.File {
		switch {
		case !f.Mode().IsRegular():
			return ResList{}, ErrContainer
		case f.Name == "ResList.bin" && res == nil:
			res = f
		case f.Name == "lastdiff.bin" && !hasDiff:
			hasDiff = true
		default:
			return ResList{}, ErrContainer
		}
	}
	if res == nil || res.UncompressedSize64 > maxContainerBytes {
		return ResList{}, ErrContainer
	}
	r, err := res.Open()
	if err != nil {
		return ResList{}, ErrContainer
	}
	defer r.Close()
	raw, err := io.ReadAll(io.LimitReader(r, maxContainerBytes+1))
	if err != nil || uint64(len(raw)) != res.UncompressedSize64 {
		return ResList{}, ErrContainer
	}
	xml, err := openWorldContainer(raw)
	if err != nil {
		return ResList{}, err
	}

	// 对基础清单复用正式交付的完整绑定校验。
	cfg.DiffHash = ""
	list, _, err := ParseDelivery(cfg, ManifestXML{ResList: xml})
	return list, err
}

func openWorldContainer(raw []byte) ([]byte, error) {
	if len(raw) < patcherHeaderSize+aes.BlockSize || !bytes.HasPrefix(raw, []byte(patcherMagic)) ||
		(len(raw)-patcherHeaderSize)%aes.BlockSize != 0 {
		return nil, ErrContainer
	}
	size := binary.LittleEndian.Uint32(raw[len(patcherMagic):patcherHeaderSize])
	if size == 0 || size > maxXMLBytes {
		return nil, ErrContainer
	}
	// 国际服公开资源格式与国服共用容器头和 IV，渠道常量不同。
	block, err := aes.NewCipher([]byte(WorldAppID + "@Patcher0"))
	if err != nil {
		return nil, ErrContainer
	}
	body := raw[patcherHeaderSize:]
	cipher.NewCBCDecrypter(block, []byte(patcherIV)).CryptBlocks(body, body)
	padding := int(body[len(body)-1])
	if padding == 0 || padding > aes.BlockSize {
		return nil, ErrContainer
	}
	end := len(body) - padding
	for _, b := range body[end:] {
		if int(b) != padding {
			return nil, ErrContainer
		}
	}
	compressed := bytes.NewReader(body[:end])
	z, err := zlib.NewReader(compressed)
	if err != nil {
		return nil, ErrContainer
	}
	defer z.Close()
	xml, err := io.ReadAll(io.LimitReader(z, int64(size)+1))
	if err != nil || len(xml) != int(size) || compressed.Len() != 0 {
		return nil, ErrContainer
	}
	return xml, nil
}

// WorldTargets 按国际服官启资源规则选择目标并规范为独立 Client 树。
func WorldTargets(list *ResList) ([]Target, error) {
	policy := ResourcePolicy{Tags: []TagRule{
		{Tag: "MoviesTag"},
		{Tag: "ManageResTag", ExcludeGlobs: []string{"/WindowsNoEditor/HT/Content/TagPatchPaks/*"}},
	}}
	resources, _, _, err := plannedResources(list, policy)
	if err != nil {
		return nil, err
	}
	const prefix = "Client/WindowsNoEditor/"
	seen := make(targetSet, len(resources))
	targets := make([]Target, 0, len(resources))
	for _, resource := range resources {
		name := resource.path
		if strings.HasPrefix(strings.ToUpper(name), "CLIENT/") {
			if !strings.HasPrefix(strings.ToUpper(name), strings.ToUpper(prefix)) {
				return nil, ErrPathUnsafe
			}
			name = name[len(prefix):]
		}
		name, err := NormalizePath(prefix + name)
		if err != nil {
			return nil, err
		}
		dual, err := seen.add(name, resource.id, resource.full.Kind == SourcePakRange)
		if err != nil {
			return nil, err
		}
		if !dual {
			targets = append(targets, Target{Path: name, Tag: resource.tag, MD5: resource.id.MD5, Size: resource.id.Size, Action: ActionFull, Full: resource.full})
		}
	}
	return targets, seen.validate()
}
