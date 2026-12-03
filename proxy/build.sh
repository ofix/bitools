#!/usr/bin/env bash
set -euo pipefail

OUTPUT_DIR="./bin"
ENABLE_FIPS="1"
OS_ARG=""
ROLE=""
BUILD_TEST="0"

ALL_PLATFORMS=("linux-arm64" "darwin-arm64" "windows-amd64")
ALL_ROLES=("server" "client")

# 简写别名映射
declare -A alias_map
alias_map["linux"]="linux-arm64"
alias_map["mac"]="darwin-arm64"
alias_map["windows"]="windows-amd64"

# 完整平台 -> GOOS GOARCH
declare -A map_goos
declare -A map_goarch
map_goos["linux-arm64"]="linux"
map_goarch["linux-arm64"]="arm64"
map_goos["darwin-arm64"]="darwin"
map_goarch["darwin-arm64"]="arm64"
map_goos["windows-amd64"]="windows"
map_goarch["windows-amd64"]="amd64"

usage() {
  cat <<EOF
Usage: $0 [OPTIONS]

Options:
  --os PLATFORM         平台简写：linux | mac | windows
                        不传：编译全部平台，产物带平台后缀
  --role ROLE           角色：server | client
                        不传：同时编译 server + client
  -o DIR                输出目录，默认 ./bin
  --nofips              关闭 GOFIPS140=latest
  --test                额外编译 test 程序
  -h, --help            帮助

Examples:
# 无参：全平台编译，文件名带平台后缀
./build.sh

# 指定单平台编译，产物不带后缀
./build.sh --os linux --role server
./build.sh --os windows --role client
EOF
}

# 参数解析
while [[ $# -gt 0 ]]; do
  case "$1" in
    --os)
      OS_ARG="$2"
      shift 2
      ;;
    --role)
      ROLE="$2"
      shift 2
      ;;
    -o)
      OUTPUT_DIR="$2"
      shift 2
      ;;
    --nofips)
      ENABLE_FIPS="0"
      shift
      ;;
    --test)
      BUILD_TEST="1"
      shift
      ;;
    -h|--help)
      usage
      exit 0
      ;;
    *)
      echo "❌ Unknown argument: $1"
      usage
      exit 1
      ;;
  esac
done

# 解析平台列表
FULL_BUILD="0"
if [[ -z "${OS_ARG}" ]]; then
  BUILD_PLATFORMS=("${ALL_PLATFORMS[@]}")
  FULL_BUILD="1"
else
  if [[ -v alias_map[${OS_ARG}] ]]; then
    real_plat="${alias_map[${OS_ARG}]}"
  else
    real_plat="${OS_ARG}"
  fi
  if [[ ! -v map_goos[${real_plat}] ]]; then
    echo "❌ 非法平台 '${OS_ARG}'，可选简写：linux mac windows"
    exit 1
  fi
  BUILD_PLATFORMS=("${real_plat}")
fi

# 解析角色列表
if [[ -z "${ROLE}" ]]; then
  BUILD_ROLES=("${ALL_ROLES[@]}")
else
  if [[ "${ROLE}" != "server" && "${ROLE}" != "client" ]]; then
    echo "❌ --role 只能是 server / client"
    exit 1
  fi
  BUILD_ROLES=("${ROLE}")
fi

mkdir -p "${OUTPUT_DIR}"

build() {
  local src="$1"
  local out="$2"
  local goos="$3"
  local goarch="$4"

  echo "========================================"
  echo "GOOS=${goos} GOARCH=${goarch}"
  echo "SRC: ${src}"
  echo "OUT: ${out}"

  export CGO_ENABLED=0
  export GOOS="${goos}"
  export GOARCH="${goarch}"
  if [[ "${ENABLE_FIPS}" == "1" ]]; then
    export GOFIPS140=latest
  else
    unset GOFIPS140
  fi

  go build -ldflags="-s -w" -o "${out}" "${src}"
  echo "✅ 完成: ${out}"
}

# 遍历编译
for plat in "${BUILD_PLATFORMS[@]}"; do
  gos="${map_goos[$plat]}"
  garch="${map_goarch[$plat]}"

  for r in "${BUILD_ROLES[@]}"; do
    if [[ "${r}" == "server" && "${gos}" == "windows" ]]; then
      echo "⏭ 跳过：windows 不支持 server"
      continue
    fi

    if [[ "${r}" == "server" ]]; then
      src="./cmd/server"
      base="proxy.server"
    else
      src="./cmd/client"
      base="httpd"
    fi

    if [[ "${FULL_BUILD}" == "1" ]]; then
      # 全量编译，加后缀
      if [[ "${gos}" == "windows" ]]; then
        bin="${base}.${plat}.exe"
      else
        bin="${base}.${plat}"
      fi
    else
      # 指定单平台，原名
      if [[ "${gos}" == "windows" ]]; then
        bin="${base}.exe"
      else
        bin="${base}"
      fi
    fi

    build "${src}" "${OUTPUT_DIR}/${bin}" "${gos}" "${garch}"
  done
done

# test 程序
if [[ "${BUILD_TEST}" == "1" ]]; then
  echo -e "\n👉 编译 test (darwin-arm64)"
  if [[ "${FULL_BUILD}" == "1" ]]; then
    test_bin="test.darwin-arm64"
  else
    test_bin="test"
  fi
  build "./cmd/test" "${OUTPUT_DIR}/${test_bin}" "darwin" "arm64"
fi

echo -e "\n 全部编译完成，输出目录：${OUTPUT_DIR}"
ls -lh "${OUTPUT_DIR}"
