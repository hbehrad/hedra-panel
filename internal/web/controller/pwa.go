package controller

import (
	"io/fs"
	"net/http"

	"github.com/gin-gonic/gin"
)

type pwaAsset struct {
	path        string
	contentType string
}

var pwaAssets = map[string]pwaAsset{
	"manifest.webmanifest": {path: "dist/manifest.webmanifest", contentType: "application/manifest+json; charset=utf-8"},
	"pwa-register.js":      {path: "dist/pwa-register.js", contentType: "application/javascript; charset=utf-8"},
	"service-worker.js":    {path: "dist/service-worker.js", contentType: "application/javascript; charset=utf-8"},
	"icons/3x-ui-16.png":   {path: "dist/icons/3x-ui-16.png", contentType: "image/png"},
	"icons/3x-ui-24.png":   {path: "dist/icons/3x-ui-24.png", contentType: "image/png"},
	"icons/3x-ui-32.png":   {path: "dist/icons/3x-ui-32.png", contentType: "image/png"},
	"icons/3x-ui-64.png":   {path: "dist/icons/3x-ui-64.png", contentType: "image/png"},
	"icons/3x-ui-192.png":  {path: "dist/icons/3x-ui-192.png", contentType: "image/png"},
	"icons/3x-ui-512.png":  {path: "dist/icons/3x-ui-512.png", contentType: "image/png"},
}

// brandAssets are the panel logos. They live in `frontend/public/`, so Vite
// copies them to the root of `internal/web/dist/` on every build — not into
// the hashed `assets/` subtree. They are served from here, alongside the other
// dist-root files, because the `/assets/` route only reaches the bundle.
var brandAssets = map[string]pwaAsset{
	"hedra-icon.png": {path: "dist/hedra-icon.png", contentType: "image/png"},
	"hedra-icon.jpg": {path: "dist/hedra-icon.jpg", contentType: "image/jpeg"},
}

func servePWAAsset(c *gin.Context, assetName string) {
	asset, ok := pwaAssets[assetName]
	if !ok {
		c.AbortWithStatus(http.StatusNotFound)
		return
	}
	serveAsset(c, asset)
}

// serveAsset reads an already-resolved asset off the embedded dist FS. The
// lookup and the read are separate steps so brand logos, which are not PWA
// assets, can share the same reader.
func serveAsset(c *gin.Context, asset pwaAsset) {
	body, err := fs.ReadFile(distFS, asset.path)
	if err != nil {
		c.AbortWithStatus(http.StatusNotFound)
		return
	}

	c.Header("Cache-Control", "no-cache, no-store, must-revalidate")
	c.Header("Pragma", "no-cache")
	c.Header("Expires", "0")
	c.Data(http.StatusOK, asset.contentType, body)
}

func ServePWAManifest(c *gin.Context) {
	servePWAAsset(c, "manifest.webmanifest")
}

func ServePWARegister(c *gin.Context) {
	servePWAAsset(c, "pwa-register.js")
}

func ServePWAServiceWorker(c *gin.Context) {
	servePWAAsset(c, "service-worker.js")
}

func ServePWAIcon(c *gin.Context) {
	servePWAAsset(c, "icons/"+c.Param("name"))
}

// ServeBrandLogo serves the panel logo from the dist root. The frontend asks
// for `/hedra-icon.png`, not `/assets/hedra-icon.png`, because that is where
// the build actually puts it — the `/assets/` route only reaches the Vite
// bundle.
func ServeBrandLogo(c *gin.Context) {
	asset, ok := brandAssets["hedra-icon."+c.Param("ext")]
	if !ok {
		c.AbortWithStatus(http.StatusNotFound)
		return
	}
	serveAsset(c, asset)
}
