package lphcache

// ByteView 只读的字节视图，用于缓存数据
type ByteView struct {
	byte []byte //小写字母，为只读形式
}

func (b ByteView) Len() int {
	return len(b.byte)
}

func (b ByteView) ByteSlice() []byte { //切片是引用传递，如果不克隆，调用方拿到后 result[0] = 'X'，缓存里的数据被改了！
	return cloneBytes(b.byte)
}

func (b ByteView) String() string {
	return string(b.byte)
}

func cloneBytes(b []byte) []byte {
	c := make([]byte, len(b))
	copy(c, b) //创建一个副本c
	return c
}
