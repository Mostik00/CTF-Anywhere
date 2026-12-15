package main

import (
	"archive/tar"
	"bytes"
	"encoding/binary"
	"mime/multipart"
	"os"
	"strings"
	"testing"
)

const sampleOVF = `<Envelope xmlns:ovf="urn:ovf" xmlns:rasd="urn:rasd">
  <References><File ovf:id="disk1" ovf:href="lab%20disk.vdi"/></References>
  <DiskSection><Disk ovf:fileRef="disk1"/></DiskSection>
  <VirtualSystem><VirtualHardwareSection>
    <Item><rasd:ResourceType>3</rasd:ResourceType><rasd:VirtualQuantity>2</rasd:VirtualQuantity></Item>
    <Item><rasd:ResourceType>4</rasd:ResourceType><rasd:AllocationUnits>byte * 2^30</rasd:AllocationUnits><rasd:VirtualQuantity>1</rasd:VirtualQuantity></Item>
  </VirtualHardwareSection></VirtualSystem>
</Envelope>`

func TestOVFReferences(t *testing.T) {
	for _, change := range [][2]string{
		{"lab%20disk.vdi", "other.vdi"},
		{"lab%20disk.vdi", "%2e%2e%2flab%20disk.vdi"},
		{"lab%20disk.vdi", "https://example.org/lab%20disk.vdi"},
		{"ovf:href", `ovf:compression="gzip" ovf:href`},
		{"disk1", "missing"},
		{"</References>", `<File ovf:id="disk1" ovf:href="lab%20disk.vdi"/></References>`},
		{"</DiskSection>", "<Disk/></DiskSection>"},
		{"</Envelope>", "<VirtualSystem/></Envelope>"},
		{"</Envelope>", ""},
	} {
		if parseOVF([]byte(strings.Replace(sampleOVF, change[0], change[1], 1)), "lab disk.vdi", &source{}) == nil {
			t.Errorf("accepted invalid descriptor after replacing %q with %q", change[0], change[1])
		}
	}
}

func TestOVA(t *testing.T) {
	for _, extra := range []string{"", "../file.mf", "lab.ovf", "second.vdi", "second.ovf", "link.cert", "extra.iso"} {
		t.Run("extra="+extra, func(t *testing.T) {
			var buf bytes.Buffer
			tw := tar.NewWriter(&buf)
			add := func(name, data string) {
				t.Helper()
				header := &tar.Header{Name: name, Size: int64(len(data)), Typeflag: tar.TypeReg}
				if name == "link.cert" {
					header.Typeflag = tar.TypeSymlink
					header.Linkname = "lab.ovf"
				}
				if err := tw.WriteHeader(header); err != nil {
					t.Fatal(err)
				}
				if _, err := tw.Write([]byte(data)); err != nil {
					t.Fatal(err)
				}
			}
			disk := strings.Repeat("d", 512)
			add("lab disk.vdi", disk)
			add("./lab.ovf", sampleOVF)
			add("lab.mf", "manifest")
			if extra != "" {
				add(extra, "")
			}
			if err := tw.Close(); err != nil {
				t.Fatal(err)
			}
			f, err := os.CreateTemp(t.TempDir(), "disk")
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			var src source
			name, err := readOVA(&buf, f, &src)
			if extra != "" {
				if err == nil {
					t.Fatal("accepted unexpected archive entry")
				}
				return
			}
			if err != nil || name != "lab disk.vdi" || src.CPU != 2 || src.RAM != 1024 {
				t.Fatalf("unexpected appliance %q %+v %v", name, src, err)
			}
			contents, err := os.ReadFile(f.Name())
			if err != nil || string(contents) != disk {
				t.Fatal("disk did not match")
			}
		})
	}
}

func TestSourceDiskHeaders(t *testing.T) {
	le := binary.LittleEndian
	b := make([]byte, 512)
	copy(b, "KDMV")
	le.PutUint64(b[12:], 32<<21)
	if diskFormat("lab.VMDK", b) != "vmdk" || diskFormat("lab.vdi", b) != "" || diskFormat("lab.vmdk", b[:100]) != "" {
		t.Fatal("VMDK detection")
	}
	le.PutUint64(b[12:], (32<<21)+1)
	if diskFormat("lab.vmdk", b) != "" {
		t.Fatal("oversized VMDK")
	}
	clear(b)
	le.PutUint32(b[64:], 0xbeda107f)
	le.PutUint64(b[368:], 32<<30)
	for _, kind := range []uint32{1, 2, 3, 4} {
		le.PutUint32(b[76:], kind)
		if (diskFormat("lab.vdi", b) == "vdi") != (kind <= 2) {
			t.Fatalf("VDI type %d", kind)
		}
	}
	le.PutUint32(b[76:], 1)
	le.PutUint64(b[368:], (32<<30)+1)
	if diskFormat("lab.vdi", b) != "" {
		t.Fatal("oversized VDI")
	}
}

func TestOVFUpload(t *testing.T) {
	disk := strings.Repeat("d", 512)
	for _, tc := range []struct {
		files []string
		ok    bool
	}{
		{[]string{"demo.ovf", "lab disk.vdi"}, true},
		{[]string{"demo.ovf"}, false},
		{[]string{"demo.ovf", "other.vdi"}, false},
		{[]string{"demo.ovf", "lab disk.vdi", "extra.vdi"}, false},
		{[]string{"demo.ovf", "lab disk.img"}, false},
	} {
		t.Run(strings.Join(tc.files, "+"), func(t *testing.T) {
			var buf bytes.Buffer
			form := multipart.NewWriter(&buf)
			for _, name := range tc.files {
				part, err := form.CreateFormFile("image", name)
				if err != nil {
					t.Fatal(err)
				}
				data := disk
				if name == "demo.ovf" {
					data = sampleOVF
					if len(tc.files) > 1 && tc.files[1] == "lab disk.img" {
						data = strings.ReplaceAll(data, ".vdi", ".img")
					}
				}
				if _, err = part.Write([]byte(data)); err != nil {
					t.Fatal(err)
				}
			}
			if err := form.Close(); err != nil {
				t.Fatal(err)
			}
			parts := multipart.NewReader(&buf, form.Boundary())
			p, err := parts.NextPart()
			if err != nil {
				t.Fatal(err)
			}
			f, err := os.CreateTemp(t.TempDir(), "disk")
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			src, name, err := importAppliance(parts, p, f)
			if (err == nil) != tc.ok {
				t.Fatalf("unexpected import result %v", err)
			}
			if tc.ok && (src.Kind != "ovf" || src.SHA != digest(disk) || name != "lab disk.vdi") {
				t.Fatalf("unexpected source %q %+v", name, src)
			}
		})
	}
}
