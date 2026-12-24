package internal

import (
	"bytes"
	"crypto/rand"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"net/netip"
	"net/url"
	"reflect"
	"strings"
	"unsafe"
)

const (
	prime64  = 1099511628211
	offset64 = 14695981039346656037
)

type Integer interface {
	int | int64 | int32 | uint | uint64 | uint32
}

func MaskByByte(content []byte, key []byte) {
	var n = len(content)
	for i := 0; i < n; i++ {
		var idx = i & 3
		content[i] ^= key[idx]
	}
}

func ComputeAcceptKey(challengeKey string) string {
	h := sha1.New()
	buf := []byte(challengeKey)
	buf = append(buf, MagicNumber...)
	h.Write(buf)
	return base64.StdEncoding.EncodeToString(h.Sum(nil))
}

const (
	// 单个掩码的长度
	// Length of a single mask key
	maskKeySize = 4

	// 掩码缓冲区大小, 必须是 maskKeySize 的整数倍, 保证单个掩码不会跨越缓冲区边界
	// Mask key buffer size, must be a multiple of maskKeySize so a single key never straddles the boundary
	maskKeyBufferSize = 512
)

// 编译期断言: maskKeyBufferSize 必须是 maskKeySize 的整数倍
// Compile-time assertion: maskKeyBufferSize must be a multiple of maskKeySize
var _ = [1]struct{}{}[maskKeyBufferSize%maskKeySize]

// MaskKeyGenerator 掩码生成器, 批量从 crypto/rand 取数后逐段使用.
// 每个客户端连接持有自己的实例, 避免全局内存池的竞争与 GC 回收.
// MaskKeyGenerator produces mask keys from a batch of crypto/rand bytes. Each client
// connection owns one instance, avoiding the contention and GC churn of a global pool.
type MaskKeyGenerator struct {
	buf [maskKeyBufferSize]byte
	off int
}

// NewMaskKeyGenerator 创建一个掩码生成器
// Creates a mask key generator
func NewMaskKeyGenerator() *MaskKeyGenerator { return new(MaskKeyGenerator) }

// NewMaskKey 生成一个掩码.
// 非并发安全, 由所属连接串行调用. RFC6455 要求掩码不可预测.
// Generates a mask key. It is not safe for concurrent use and is serialized by the
// owning connection. RFC 6455 requires the mask key to be unpredictable.
func (c *MaskKeyGenerator) NewMaskKey() (key [4]byte, err error) {
	if c.off == 0 {
		if _, err = rand.Read(c.buf[:]); err != nil {
			return key, err
		}
	}
	copy(key[:], c.buf[c.off:c.off+maskKeySize])
	c.off = (c.off + maskKeySize) % maskKeyBufferSize
	return key, nil
}

// MethodExists
// if nil return false
func MethodExists(in any, method string) (reflect.Value, bool) {
	if in == nil || method == "" {
		return reflect.Value{}, false
	}
	p := reflect.TypeOf(in)
	if p.Kind() == reflect.Ptr {
		p = p.Elem()
	}
	if p.Kind() != reflect.Struct {
		return reflect.Value{}, false
	}
	object := reflect.ValueOf(in)
	newMethod := object.MethodByName(method)
	if !newMethod.IsValid() {
		return reflect.Value{}, false
	}
	return newMethod, true
}

func StringToBytes(s string) []byte {
	return unsafe.Slice(unsafe.StringData(s), len(s))
}

func FnvString(s string) uint64 {
	var h = uint64(offset64)
	for _, b := range s {
		h *= prime64
		h ^= uint64(b)
	}
	return h
}

func FnvNumber[T Integer](x T) uint64 {
	var h = uint64(offset64)
	h *= prime64
	h ^= uint64(x)
	return h
}

// MaskXOR 计算掩码
func MaskXOR(b []byte, key []byte) {
	MaskXOROffset(b, key, 0)
}

// MaskXOROffset 从指定偏移开始计算掩码, 用于分块读取时跨调用续算掩码位置.
func MaskXOROffset(b []byte, key []byte, offset int) {
	if len(b) == 0 {
		return
	}
	offset &= 3
	var maskKey = rotateMaskKey32(binary.LittleEndian.Uint32(key), offset)
	var key64 = uint64(maskKey)<<32 + uint64(maskKey)

	for len(b) >= 64 {
		v := binary.LittleEndian.Uint64(b)
		binary.LittleEndian.PutUint64(b, v^key64)
		v = binary.LittleEndian.Uint64(b[8:16])
		binary.LittleEndian.PutUint64(b[8:16], v^key64)
		v = binary.LittleEndian.Uint64(b[16:24])
		binary.LittleEndian.PutUint64(b[16:24], v^key64)
		v = binary.LittleEndian.Uint64(b[24:32])
		binary.LittleEndian.PutUint64(b[24:32], v^key64)
		v = binary.LittleEndian.Uint64(b[32:40])
		binary.LittleEndian.PutUint64(b[32:40], v^key64)
		v = binary.LittleEndian.Uint64(b[40:48])
		binary.LittleEndian.PutUint64(b[40:48], v^key64)
		v = binary.LittleEndian.Uint64(b[48:56])
		binary.LittleEndian.PutUint64(b[48:56], v^key64)
		v = binary.LittleEndian.Uint64(b[56:64])
		binary.LittleEndian.PutUint64(b[56:64], v^key64)
		b = b[64:]
	}

	for len(b) >= 8 {
		v := binary.LittleEndian.Uint64(b[:8])
		binary.LittleEndian.PutUint64(b[:8], v^key64)
		b = b[8:]
	}

	var start = offset & 3
	for i := range b {
		b[i] ^= key[(start+i)&3]
	}
}

func rotateMaskKey32(maskKey uint32, offset int) uint32 {
	switch offset & 3 {
	case 1:
		return (maskKey >> 8) | (maskKey << 24)
	case 2:
		return (maskKey >> 16) | (maskKey << 16)
	case 3:
		return (maskKey >> 24) | (maskKey << 8)
	default:
		return maskKey
	}
}

// InCollection 检查给定的字符串 elem 是否在字符串切片 elems 中
// Checks if the given string elem is in the string slice elems.
func InCollection(elem string, elems []string) bool {
	for _, item := range elems {
		if item == elem {
			return true
		}
	}
	return false
}

// GetIntersectionElem 获取两个字符串切片 a 和 b 的交集中的一个元素
// Gets an element in the intersection of two string slices a and b
func GetIntersectionElem(a, b []string) string {
	for _, item := range a {
		if InCollection(item, b) {
			return item
		}
	}
	return ""
}

// Split 分割给定的字符串 s，使用 sep 作为分隔符。空值将会被过滤掉。
// Splits the given string s using sep as the separator. Empty values will be filtered out.
func Split(s string, sep string) []string {
	var list = strings.Split(s, sep)
	var j = 0
	for _, v := range list {
		if v = strings.TrimSpace(v); v != "" {
			list[j] = v
			j++
		}
	}
	return list[:j]
}

func HttpHeaderEqual(a, b string) bool {
	return strings.ToLower(a) == strings.ToLower(b)
}

func HttpHeaderContains(a, b string) bool {
	return strings.Contains(strings.ToLower(a), strings.ToLower(b))
}

func SelectValue[T any](ok bool, a, b T) T {
	if ok {
		return a
	}
	return b
}

func ToBinaryNumber[T Integer](n T) T {
	var x T = 1
	for x < n {
		x *= 2
	}
	return x
}

// BinaryPow 返回2的n次方
func BinaryPow(n int) int {
	var ans = 1
	for i := 0; i < n; i++ {
		ans <<= 1
	}
	return ans
}

// BufferReset 重置buffer底层的切片
// Reset the buffer's underlying slice
// 注意：修改后面的属性一定要加偏移量，否则可能会导致未定义的行为。
// Note: Be sure to add an offset when modifying the following properties, otherwise it may lead to undefined behavior.
func BufferReset(b *bytes.Buffer, p []byte) { *(*[]byte)(unsafe.Pointer(b)) = p }

// IsZero 零值判断
func IsZero[T comparable](v T) bool {
	var zero T
	return v == zero
}

// WithDefault 如果原值为零值, 返回新值, 否则返回原值
func WithDefault[T comparable](rawValue, newValue T) T {
	if IsZero(rawValue) {
		return newValue
	}
	return rawValue
}

func Min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func Max(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func IsSameSlice[T comparable](a, b []T) bool {
	if len(a) != len(b) {
		return false
	}
	for i, v := range a {
		if v != b[i] {
			return false
		}
	}
	return true
}

func IsIPv6(ipStr string) bool {
	// netip.ParseAddr accepts zones (fe80::1%eth0), which net.ParseIP rejects,
	// and Is6 stays true for IPv4-mapped addresses (::ffff:192.0.2.1).
	ip, err := netip.ParseAddr(ipStr)
	return err == nil && ip.Is6()
}

// GetAddrFromURL 根据URL获取网络连接地址
// Get the network connection address based on the URL
func GetAddrFromURL(URL *url.URL, tlsEnabled bool) string {
	port := SelectValue(URL.Port() == "", SelectValue(tlsEnabled, "443", "80"), URL.Port())
	hostname := URL.Hostname()
	if hostname == "" {
		hostname = "127.0.0.1"
	}
	if IsIPv6(hostname) {
		hostname = "[" + hostname + "]"
	}
	return hostname + ":" + port
}
