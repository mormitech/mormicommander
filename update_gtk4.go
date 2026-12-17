//go:build !gtk3

package main

// linuxGTK3: this is the Linux build for older WebKitGTK (EXTRA_TAGS=gtk3), so updates fetch the -gtk3 package.
const linuxGTK3 = false
