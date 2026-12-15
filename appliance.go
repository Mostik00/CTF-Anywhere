package main

import (
	"archive/tar"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"strings"
)

const maxUpload int64 = 4 << 30
const maxDescriptor = 2 << 20

type source struct {
	Kind, SHA string
	CPU, RAM  int
}

// File names are used only to match references. No client-controlled name
// becomes a filesystem path, QEMU option or URL.
func localName(s string) bool {
	return s != "" && s != "." && s != ".." && len(s) <= 512 && !strings.ContainsAny(s, "/\\:\x00")
}

func extension(name string) string {
	return strings.TrimPrefix(strings.ToLower(path.Ext(name)), ".")
}

func parseOVF(data []byte, disk string, src *source) error {
	var envelope struct {
		XMLName xml.Name `xml:"Envelope"`
		Files   []struct {
			ID          string `xml:"id,attr"`
			Href        string `xml:"href,attr"`
			Compression string `xml:"compression,attr"`
		} `xml:"References>File"`
		Disks []struct {
			Ref string `xml:"fileRef,attr"`
		} `xml:"DiskSection>Disk"`
		Systems []struct {
			Items []struct {
				Type     int    `xml:"ResourceType"`
				Quantity int    `xml:"VirtualQuantity"`
				Units    string `xml:"AllocationUnits"`
			} `xml:"VirtualHardwareSection>Item"`
		} `xml:"VirtualSystem"`
	}
	if len(data) > maxDescriptor || xml.Unmarshal(data, &envelope) != nil || len(envelope.Disks) != 1 || len(envelope.Systems) != 1 || envelope.Disks[0].Ref == "" {
		return errors.New("Choose an OVF with one virtual machine and one disk")
	}
	matches := 0
	for _, file := range envelope.Files {
		if file.ID != envelope.Disks[0].Ref {
			continue
		}
		name, err := url.PathUnescape(file.Href)
		if err != nil || !localName(name) || name != disk || (file.Compression != "" && file.Compression != "identity") {
			return errors.New("Select the original uncompressed disk named by the OVF")
		}
		matches++
	}
	if matches != 1 {
		return errors.New("OVF disk reference is missing or ambiguous")
	}
	for _, item := range envelope.Systems[0].Items {
		if item.Quantity <= 0 {
			continue
		}
		switch item.Type {
		case 3:
			src.CPU = item.Quantity
		case 4:
			switch strings.ToLower(strings.ReplaceAll(item.Units, " ", "")) {
			case "byte*2^20", "megabytes", "mib", "mb":
				src.RAM = item.Quantity
			case "byte*2^30", "gigabytes", "gib", "gb":
				if item.Quantity <= 1<<20 {
					src.RAM = item.Quantity * 1024
				}
			case "byte", "bytes":
				src.RAM = item.Quantity >> 20
			}
		}
	}
	return nil
}

func copyDisk(out *os.File, in io.Reader, limit int64) error {
	n, err := io.Copy(out, io.LimitReader(in, limit+1))
	if n > limit {
		return errors.New("Upload exceeds 4 GiB")
	}
	if err != nil || n < 512 {
		return errors.New("Incomplete disk or insufficient storage")
	}
	return nil
}

// Stream a flat appliance without unpacking the archive into a directory.
func readOVA(in io.Reader, out *os.File, src *source) (string, error) {
	tr := tar.NewReader(in)
	var descriptor []byte
	var disk string
	seen := map[string]bool{}
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", errors.New("Invalid OVA tar archive")
		}
		name := strings.TrimPrefix(h.Name, "./")
		if h.Typeflag != tar.TypeReg || !localName(name) || seen[name] || len(seen) >= 16 || h.Size > maxUpload {
			return "", errors.New("OVA must contain unique regular files in a single flat archive")
		}
		seen[name] = true
		switch extension(name) {
		case "ovf":
			if descriptor != nil || h.Size <= 0 || h.Size > maxDescriptor {
				return "", errors.New("Expected one OVF up to 2 MiB")
			}
			descriptor, err = io.ReadAll(tr)
		case "vmdk", "vdi":
			if disk != "" {
				return "", errors.New("Multi-disk appliances are unsupported")
			}
			disk = name
			err = copyDisk(out, tr, maxUpload)
		case "mf", "cert", "nvram":
			if h.Size > maxDescriptor {
				return "", errors.New("Oversized appliance metadata")
			}
		default:
			return "", errors.New("OVA supports one OVF and one VMDK or VDI disk")
		}
		if err != nil {
			return "", err
		}
	}
	if disk == "" {
		return "", errors.New("OVA disk missing")
	}
	return disk, parseOVF(descriptor, disk, src)
}

func importAppliance(parts *multipart.Reader, part *multipart.Part, f *os.File) (*source, string, error) {
	src := &source{Kind: extension(part.FileName())}
	h := sha256.New()
	in := io.TeeReader(part, h)
	name := part.FileName()
	var err error
	switch src.Kind {
	case "ova":
		archive := &io.LimitedReader{R: in, N: maxUpload + 1}
		name, err = readOVA(archive, f, src)
		if err == nil {
			_, err = io.Copy(io.Discard, archive)
			if archive.N == 0 {
				return nil, "", errors.New("OVA exceeds 4 GiB")
			}
		}
	case "ovf":
		desc, e := io.ReadAll(io.LimitReader(part, maxDescriptor+1))
		if e != nil || len(desc) > maxDescriptor {
			return nil, "", errors.New("OVF must fit in 2 MiB")
		}
		companion, e := parts.NextPart()
		if e != nil || companion.FormName() != "image" {
			return nil, "", errors.New("Select the OVF and its disk together")
		}
		name = companion.FileName()
		if extension(name) != "vmdk" && extension(name) != "vdi" {
			return nil, "", errors.New("Select the OVF and a matching VMDK or VDI disk")
		}
		if err = parseOVF(desc, name, src); err == nil {
			err = copyDisk(f, io.TeeReader(companion, h), maxUpload-int64(len(desc)))
		}
	default:
		err = copyDisk(f, in, maxUpload)
	}
	if err != nil {
		return nil, "", err
	}
	if _, err = parts.NextPart(); err != io.EOF {
		return nil, "", errors.New("Unexpected files or upload exceeds 4 GiB")
	}
	src.SHA = hex.EncodeToString(h.Sum(nil))
	return src, name, nil
}

func diskFormat(name string, head []byte) string {
	if len(head) < 512 {
		return ""
	}
	le := binary.LittleEndian
	switch extension(name) {
	case "vmdk":
		if string(head[:4]) == "KDMV" && le.Uint64(head[12:]) > 0 && le.Uint64(head[12:]) <= 32<<21 {
			return "vmdk"
		}
	case "vdi":
		t := le.Uint32(head[76:])
		if le.Uint32(head[64:]) == 0xbeda107f && (t == 1 || t == 2) && le.Uint64(head[368:]) > 0 && le.Uint64(head[368:]) <= 32<<30 {
			return "vdi"
		}
	}
	return ""
}

func convert(ctx context.Context, f *os.File, kind string, size int64) error {
	tr := &http.Transport{DisableKeepAlives: true, DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return dialSocket(ctx, "/convert/convert")
	}}
	client := http.Client{Transport: tr, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, err := http.NewRequestWithContext(ctx, "POST", "http://converter/convert/"+kind, io.NewSectionReader(f, 0, size))
	if err != nil {
		return err
	}
	req.ContentLength = size
	res, err := client.Do(req)
	if err != nil {
		return errors.New("Converter unavailable. Check the converter service")
	}
	defer res.Body.Close()
	if res.StatusCode != 200 || res.ContentLength < 512 || res.ContentLength > maxUpload {
		return errors.New("Conversion failed. Use a standalone VDI or single-file sparse VMDK up to 32 GiB virtual and 4 GiB converted")
	}
	// The converter consumes the complete input before responding.
	if f.Truncate(0) != nil {
		return errors.New("Cannot prepare converted image")
	}
	if _, err = f.Seek(0, io.SeekStart); err != nil {
		return err
	}
	return copyDisk(f, res.Body, maxUpload)
}
