module github.com/kbukum/gokit/vectorstore/qdrant

go 1.27.5

require (
	github.com/google/uuid v1.6.0
	github.com/kbukum/gokit v0.3.0-alpha.1
	github.com/kbukum/gokit/vectorstore v0.3.0-alpha.1
)

require (
	github.com/fsnotify/fsnotify v1.10.1 // indirect
	github.com/zeebo/blake3 v0.3.0 // indirect
	golang.org/x/sys v0.51.0 // indirect
)

replace (
	github.com/kbukum/gokit => ../../
	github.com/kbukum/gokit/vectorstore => ../
)
