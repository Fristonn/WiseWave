package main

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"

	"wisewave/src/app/native/updates"
)

func verifyMyGoArchive(directory, version, architecture string) error {
	manifestPath := filepath.Join(directory, "update-windows-"+architecture+".json")
	data, err := os.ReadFile(manifestPath)
	if err != nil {
		return err
	}
	var manifest struct {
		Version   string `json:"version"`
		Size      int64  `json:"size"`
		Signature string `json:"signature"`
	}
	if err := json.Unmarshal(data, &manifest); err != nil {
		return err
	}
	archive, err := os.Open(filepath.Join(directory, "wisewave-"+version+"-windows-"+architecture+".tar.gz"))
	if err != nil {
		return err
	}
	defer archive.Close()
	hash := sha256.New()
	size, err := io.Copy(hash, archive)
	if err != nil {
		return err
	}
	if manifest.Version != version || size <= 0 || size != manifest.Size {
		return errors.New("MyGo archive does not match its manifest")
	}
	return updates.VerifyArchiveDigest(hash.Sum(nil), manifest.Signature)
}

func writeReleaseNotes(version, amd64, arm64, target string) error {
	changelog, err := os.ReadFile("CHANGELOG.md")
	if err != nil {
		return err
	}
	markdown := "\n" + strings.ReplaceAll(string(changelog), "\r\n", "\n")
	_, section, found := strings.Cut(markdown, "\n## "+version+"\n")
	notes, _, _ := strings.Cut(section, "\n## ")
	notes = strings.TrimSpace(notes)
	if !found || notes == "" {
		return errors.New("missing release notes for " + version)
	}
	for _, installer := range []struct{ path, architecture string }{{amd64, "amd64"}, {arm64, "arm64"}} {
		if err := verifyMyGoArchive(filepath.Dir(installer.path), version, installer.architecture); err != nil {
			return fmt.Errorf("verify %s update: %w", installer.architecture, err)
		}
	}
	key := os.Getenv("MYGO_UPDATER_PRIVATE_KEY")
	amd64Signature, err := updates.InstallerSignature(amd64, version, "amd64", key)
	if err != nil {
		return err
	}
	arm64Signature, err := updates.InstallerSignature(arm64, version, "arm64", key)
	if err != nil {
		return err
	}
	body := "### what's new\n\n" + notes + "\n\n" + updates.SignatureComment(amd64Signature, arm64Signature) + "\n"
	return os.WriteFile(target, []byte(body), 0600)
}

func main() {
	if len(os.Args) != 5 {
		log.Fatal("usage: release-notes version amd64-installer arm64-installer notes-file")
	}
	if err := writeReleaseNotes(os.Args[1], os.Args[2], os.Args[3], os.Args[4]); err != nil {
		log.Fatal(err)
	}
}
