// SPDX-License-Identifier: GPL-3.0-or-later

package launch

import (
	"crypto/sha256"
	"crypto/x509"
	"fmt"
	"os"
	"unsafe"

	"golang.org/x/sys/windows"
)

// SHA-256 of the signing leaf's DER SubjectPublicKeyInfo, shared by the
// official launcher and bridge. A key rotation requires explicit review.
const publisherKey = "83B45A0AAC8B656B3275B3D3E11B4334E7ED3A1A57ED3096EB49A55092E42F56"

var (
	wintrust       = windows.NewLazySystemDLL("wintrust.dll")
	providerData   = wintrust.NewProc("WTHelperProvDataFromStateData")
	providerSigner = wintrust.NewProc("WTHelperGetProvSignerFromChain")
	providerCert   = wintrust.NewProc("WTHelperGetProvCertFromChain")
)

// Only trust the leaf from the chain WinVerifyTrust actually verified,
// never a name, a timestamp countersigner or an extra embedded certificate.
func verifiedPublisher(f *os.File) bool {
	path, err := windows.UTF16PtrFromString(f.Name())
	if err != nil {
		return false
	}
	file := windows.WinTrustFileInfo{Size: uint32(unsafe.Sizeof(windows.WinTrustFileInfo{})), FilePath: path, File: windows.Handle(f.Fd())}
	data := windows.WinTrustData{
		Size:                            uint32(unsafe.Sizeof(windows.WinTrustData{})),
		UIChoice:                        windows.WTD_UI_NONE,
		RevocationChecks:                windows.WTD_REVOKE_WHOLECHAIN,
		UnionChoice:                     windows.WTD_CHOICE_FILE,
		FileOrCatalogOrBlobOrSgnrOrCert: unsafe.Pointer(&file),
		StateAction:                     windows.WTD_STATEACTION_VERIFY,
		ProvFlags:                       windows.WTD_REVOCATION_CHECK_CHAIN_EXCLUDE_ROOT | windows.WTD_DISABLE_MD2_MD4,
	}
	action := windows.WINTRUST_ACTION_GENERIC_VERIFY_V2
	err = windows.WinVerifyTrustEx(windows.InvalidHWND, &action, &data)
	defer func() {
		data.StateAction = windows.WTD_STATEACTION_CLOSE
		_ = windows.WinVerifyTrustEx(windows.InvalidHWND, &action, &data)
	}()
	if err != nil || data.StateData == 0 {
		return false
	}
	return pinnedSigner(data.StateData)
}

func pinnedSigner(state windows.Handle) bool {
	if providerData.Find() != nil || providerSigner.Find() != nil || providerCert.Find() != nil {
		return false
	}
	provider, _, _ := providerData.Call(uintptr(state))
	if provider == 0 {
		return false
	}
	signer, _, _ := providerSigner.Call(provider, 0, 0, 0)
	if signer == 0 {
		return false
	}
	address, _, _ := providerCert.Call(signer, 0)
	if address == 0 {
		return false
	}

	// Copy just the prefix of CRYPT_PROVIDER_CERT from our own WinTrust
	// state. Its certificate context is valid until WTD_STATEACTION_CLOSE.
	var header struct {
		Size uint32
		Cert *windows.CertContext
	}
	if windows.ReadProcessMemory(windows.CurrentProcess(), address, (*byte)(unsafe.Pointer(&header)), unsafe.Sizeof(header), nil) != nil || uintptr(header.Size) < unsafe.Sizeof(header) {
		return false
	}
	c := header.Cert
	if c == nil || c.EncodedCert == nil || c.Length == 0 || c.Length > 1<<20 {
		return false
	}
	cert, err := x509.ParseCertificate(unsafe.Slice(c.EncodedCert, c.Length))
	return err == nil && fmt.Sprintf("%X", sha256.Sum256(cert.RawSubjectPublicKeyInfo)) == publisherKey
}
