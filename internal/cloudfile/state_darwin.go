package cloudfile

// macOS keeps the sync state of every File Provider item (OneDrive, Google Drive, Dropbox, Box …) and of iCloud Drive
// under the same URL resource keys Finder's own cloud icons use, so no service needs code of its own here.

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework Foundation
#import <Foundation/Foundation.h>
#include <stdlib.h>

enum { mcUbiquitous = 1, mcDir = 2, mcUploaded = 4, mcUploading = 8, mcDownloading = 16, mcFailed = 32, mcExcluded = 64, mcHere = 128, mcStale = 256 };

static int mcCloudInUbiquity(const char *path) {
	@autoreleasepool {
		NSURL *u = [NSURL fileURLWithFileSystemRepresentation:path isDirectory:YES relativeToURL:nil];
		NSNumber *v = nil;
		return u && [u getResourceValue:&v forKey:NSURLIsUbiquitousItemKey error:nil] && v.boolValue;
	}
}

static int mcCloudFacts(const char *path) {
	@autoreleasepool {
		NSURL *u = [NSURL fileURLWithFileSystemRepresentation:path isDirectory:NO relativeToURL:nil];
		if (!u) return 0;
		NSDictionary *d = [u resourceValuesForKeys:@[ NSURLIsUbiquitousItemKey, NSURLIsDirectoryKey, NSURLUbiquitousItemIsUploadedKey,
			NSURLUbiquitousItemIsUploadingKey, NSURLUbiquitousItemIsDownloadingKey, NSURLUbiquitousItemUploadingErrorKey,
			NSURLUbiquitousItemIsExcludedFromSyncKey, NSURLUbiquitousItemDownloadingStatusKey ] error:nil];
		if (![d[NSURLIsUbiquitousItemKey] boolValue]) return 0;
		int f = mcUbiquitous;
		if ([d[NSURLIsDirectoryKey] boolValue]) f |= mcDir;
		if ([d[NSURLUbiquitousItemIsUploadedKey] boolValue]) f |= mcUploaded;
		if ([d[NSURLUbiquitousItemIsUploadingKey] boolValue]) f |= mcUploading;
		if ([d[NSURLUbiquitousItemIsDownloadingKey] boolValue]) f |= mcDownloading;
		if (d[NSURLUbiquitousItemUploadingErrorKey]) f |= mcFailed;
		if ([d[NSURLUbiquitousItemIsExcludedFromSyncKey] boolValue]) f |= mcExcluded;
		NSString *s = d[NSURLUbiquitousItemDownloadingStatusKey];
		if (![s isEqualToString:NSURLUbiquitousItemDownloadingStatusNotDownloaded]) f |= mcHere;
		if ([s isEqualToString:NSURLUbiquitousItemDownloadingStatusDownloaded]) f |= mcStale;
		return f;
	}
}
*/
import "C"

import "unsafe"

func inCloud(dir string) bool {
	p := C.CString(dir)
	defer C.free(unsafe.Pointer(p))
	return C.mcCloudInUbiquity(p) != 0
}

func itemState(path string) State {
	p := C.CString(path)
	defer C.free(unsafe.Pointer(p))
	f := C.mcCloudFacts(p)
	if f&C.mcUbiquitous == 0 {
		return None
	}
	return classify(facts{
		dir: f&C.mcDir != 0, uploaded: f&C.mcUploaded != 0, uploading: f&C.mcUploading != 0, downloading: f&C.mcDownloading != 0,
		failed: f&C.mcFailed != 0, excluded: f&C.mcExcluded != 0, here: f&C.mcHere != 0, stale: f&C.mcStale != 0,
	})
}
