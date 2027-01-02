# 内嵌 CPython

使用 [VMware WebAssembly Language Runtimes 的 CPython 3.12.0 WASI 预编译包](https://github.com/vmware-archive/webassembly-language-runtimes/releases/tag/python%2F3.12.0%2B20231211-040d5a6)，仅进行 gzip 压缩。许可证见本目录。构建前无需下载。更新时应重新核对发布方的校验和及许可证。

```sh
url='https://github.com/vmware-archive/webassembly-language-runtimes/releases/download/python/3.12.0%2B20231211-040d5a6/python-3.12.0.wasm'
curl -fL "$url" -o python.wasm
echo 'e5dc5a398b07b54ea8fdb503bf68fb583d533f10ec3f930963e02b9505f7a763  python.wasm' | sha256sum -c - && gzip -n -9 -c python.wasm > python.wasm.gz
```
