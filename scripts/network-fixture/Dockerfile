# A disposable, offline, read-only HTTP guest for the network integration test.
FROM golang:1.26-alpine AS build
COPY guest.go /src/guest.go
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /fixture /src/guest.go

FROM alpine:3.22@sha256:49340b346798875b5592e5d420241f2f9cfba5f47e62ebb1446a1b34734e898f
RUN apk add --no-cache linux-virt busybox-static syslinux xorriso kmod
COPY --from=build /fixture /guest/fixture
COPY init /guest/init
RUN set -eu; mkdir -p /guest/bin /guest/dev /guest/proc /guest/sys /guest/www /iso/isolinux; \
    cp /bin/busybox.static /guest/bin/busybox; ln -s busybox /guest/bin/sh; chmod +x /guest/init; \
    kernel=$(ls /lib/modules); for driver in e1000 af_packet; do \
        modprobe -S "$kernel" --show-depends "$driver" >>/deps; done; \
    awk '$1=="insmod" && !seen[$2]++ {print $2}' /deps >/modules; \
    while read -r module; do case "$module" in \
      *.gz) gzip -dc "$module" ;; *.xz) xz -dc "$module" ;; *) cat "$module" ;; esac >"/guest/$(basename "$module" | cut -d. -f1).ko"; \
      echo "/$(basename "$module" | cut -d. -f1).ko" >>/guest/modules; done </modules; \
    cd /guest; find . | cpio -o -H newc | gzip >/iso/initrd; cp /boot/vmlinuz-virt /iso/linux; \
    cp /usr/share/syslinux/isolinux.bin /usr/share/syslinux/ldlinux.c32 /iso/isolinux/; \
    printf 'default demo\nlabel demo\n kernel /linux\n append initrd=/initrd console=ttyS0 quiet\n' >/iso/isolinux/isolinux.cfg; \
    xorriso -as mkisofs -R -b isolinux/isolinux.bin -no-emul-boot -boot-load-size 4 -boot-info-table -o /lab.iso /iso
ENTRYPOINT ["cat","/lab.iso"]
