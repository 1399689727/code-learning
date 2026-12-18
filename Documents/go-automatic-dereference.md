# Go 自动解引用

这篇文档说明哪些指针操作可以省略显式的 `*`，以及什么时候必须先解引用。

## 1. 先理解解引用

指针保存指向变量的地址。写 `*ptr` 可以访问该地址上的值。

```go
age := 25          // 创建整数变量
ptr := &age       // 保存 age 的地址
fmt.Println(ptr)  // 输出地址
fmt.Println(*ptr) // 读取 age，输出 25
*ptr = 30         // 修改 age
fmt.Println(age)  // 输出 30
```

## 2. 可以自动解引用的操作

### 结构体指针访问字段

```go
type Person struct { // 定义人员结构体
    Name string // 姓名
    Age  int    // 年龄
}
```

```go
ptr := &Person{Name: "张三", Age: 25} // 创建结构体并取得指针
fmt.Println(ptr.Name)                 // 输出 张三
fmt.Println((*ptr).Name)             // 显式解引用，输出 张三
ptr.Age = 30                          // 修改原结构体的年龄
fmt.Println((*ptr).Age)               // 输出 30
```

`ptr.Name` 等价于 `(*ptr).Name`。如果变量是二级指针 `**Person`，需要先写 `(*ptr).Name`。

### 数组指针索引和切片

```go
nums := [3]int{10, 20, 30} // 创建数组
ptr := &nums               // ptr 的类型是 *[3]int
fmt.Println(ptr[0])        // 输出 10
fmt.Println((*ptr)[0])     // 显式解引用，输出 10
fmt.Println(ptr[:])        // 输出 [10 20 30]
ptr[1] = 99                 // 修改原数组
fmt.Println(nums)           // 输出 [10 99 30]
```

## 3. 需要显式解引用的操作

是否需要写 `*`，取决于要执行的操作。读取或修改指针指向的整个值时，使用 `*ptr`。访问结构体字段、数组指针的索引或切片时，可以使用第 2 节的简写。

### 常见类型与操作

| 指针类型 | 显式解引用示例 | 说明 |
| --- | --- | --- |
| `*int` | `*ptr + 1` | 读取整数后计算 |
| `*float64` | `*ptr * 2` | 读取浮点数后计算 |
| `*bool` | `!*ptr` | 对布尔值取反 |
| `*string` | `len(*ptr)` | 获取字符串的字节数 |
| `*[]int` | `(*ptr)[0]` | 访问切片元素 |
| `*map[string]int` | `(*ptr)["age"]` | 访问映射元素 |
| `*Person` | `person := *ptr` | 读取并复制整个结构体 |
| `**Person` | `(*ptr).Name` | 先解引用一层，再访问字段 |
| `*chan int` | `<-(*ptr)` | 从通道接收数据 |
| `*func()` | `(*ptr)()` | 调用函数 |
| 指向接口的指针 | `(*ptr).Read(buf)` | 先访问接口值，再调用其方法 |

表中假设 `ptr` 指向有效值，接口示例假设接口声明了 `Read` 方法。

### 切片指针

```go
nums := []int{10, 20, 30} // 创建切片
ptr := &nums              // ptr 的类型是 *[]int
fmt.Println((*ptr)[0])    // 输出 10
// fmt.Println(ptr[0])    // 编译失败，切片指针不能直接索引
```

### 结构体指针

```go
ptr := &Person{Name: "张三"} // 创建结构体指针
fmt.Println(ptr.Name)        // 自动解引用，输出 张三
fmt.Println((*ptr).Name)     // 显式解引用，输出 张三
person := *ptr               // 复制整个结构体值
fmt.Println(person.Name)     // 输出 张三
```

### 记忆口诀

通用原则：需要访问指针指向的数据时，通常写 *ptr；Go 对结构体字段、数组索引和切片等特定操作允许自动解引用。

```go
// 结构体指针访问字段

p := Person{Name: "张三", Age: 25} // 结构体变量
ptr := &p                        // 结构体指针
// ptr.Name 等价于 (*ptr).Name。
fmt.Println(ptr.Name)    // 自动解引用，输出 张三
fmt.Println((*ptr).Name)  // 显式解引用，输出 张三

// 数组指针访问元素

nums := [3]int{10, 20, 30} // 数组变量
ptr := &nums               // 数组指针，类型为 *[3]int
// ptr[0] 等价于 (*ptr)[0]。
fmt.Println(ptr[0])    // 自动解引用，输出 10
fmt.Println((*ptr)[0]) // 显式解引用，输出 10

```

- 访问整个值，写 `*ptr`。
- 访问结构体字段，写 `ptr.Name`，等价于 `(*ptr).Name`。
- 访问数组指针的元素，写 `arrayPtr[0]`，等价于 `(*arrayPtr)[0]`。
- 其他情况通常先解引用，再对得到的值操作。

方法调用还涉及方法集和自动取地址，见第 4 节。

## 4. 方法调用与自动取地址

方法调用可能涉及自动解引用或自动取地址。以第 2 节的 `Person` 为例。

```go
func (p Person) Print() { // 值接收者
    fmt.Println(p.Name) // 输出姓名
}

func (p *Person) SetAge(age int) { // 指针接收者
    p.Age = age // 修改原结构体
}
```

```go
person := Person{Name: "张三", Age: 25} // 创建结构体变量
ptr := &person                          // 获取结构体地址
ptr.Print()                             // 调用值接收者方法，输出 张三
(*ptr).Print()                          // 显式解引用后调用，输出 张三
person.SetAge(30)                      // Go 自动取地址
// 等价于 (&person).SetAge(30)
fmt.Println(person.Age)               // 输出 30
```

自动取地址要求值可寻址。接口赋值还要检查类型的方法集，不能依靠自动取地址满足接口。

## 5. 常见误区

- `ptr` 是指针变量，存储的是所指对象的地址，`*ptr` 访问指针指向的变量。
- `ptr.Name` 能省略显式解引用，`*ptr` 本身用于访问整个值。
- 指针为 `nil` 时，解引用或访问其指向的字段会触发 panic。使用前按需检查 `ptr != nil`。

## 6. `*int` 与 `int` 的应用场景

`int` 保存整数。`*int` 类型的变量保存整数的地址，也可以是 `nil`。普通计算优先使用 `int` 返回结果。

| 场景 | `*int` 用法 | `int` 替代方案 |
| --- | --- | --- |
| 修改原变量 | 传入地址，通过指针修改 | 返回新值，由调用者赋值 |
| 可选整数 | `nil` 表示未设置 | 增加 `bool` 表示是否设置 |
| 接收输入 | 调用需要地址的 API | 封装读取函数，返回整数和错误 |
| JSON 可选字段 | 区分空值和数字 0 | 增加存在标记或自定义解析 |

### 1. 修改原变量

```go
func increasePointer(age *int) { // 要求 age 非 nil
    *age = *age + 1 // 修改指针指向的原变量
}
```

```go
age := 25           // 创建整数变量
increasePointer(&age) // 传入地址
fmt.Println(age)    // 输出 26
```

使用整数返回值也能更新变量，调用者需要接收结果。

```go
func increaseValue(age int) int {
    return age + 1 // 返回新值
}
```

```go
age := 25
age = increaseValue(age) // 将新值赋回 age
fmt.Println(age)         // 输出 26
```

### 2. 表示可选整数

```go
type Query struct {
    Limit *int // nil 表示未设置
}
```

```go
query := Query{} // 未设置
limit := 0
query.Limit = &limit // 明确设置为 0
if query.Limit != nil {
    fmt.Println(*query.Limit) // 输出 0
}
```

可以用 `int` 和 `bool` 一起记录值和是否设置。

```go
type QueryValue struct {
    Limit    int
    HasLimit bool
}
```

```go
query := QueryValue{Limit: 0, HasLimit: true} // 明确设置为 0
if query.HasLimit {
    fmt.Println(query.Limit) // 输出 0
}
```

### 3. JSON 可选字段

当字段缺失或为 `null` 时，解码到新建结构体中的 `*int` 字段为 `nil`。数字 0 会得到指向 0 的指针。

```go
type Request struct {
    Age *int `json:"age"` // 可选年龄
}
```

| JSON | 解码后的 `Age` |
| --- | --- |
| `{}` | `nil` |
| `{"age": null}` | `nil` |
| `{"age": 0}` | 指向 0 |
| `{"age": 25}` | 指向 25 |

如果还需要区分字段缺失和显式 `null`，需要额外记录字段是否出现。

### 4. 接收输入

`fmt.Scan` 需要变量地址来写入输入。

```go
var age int
if _, err := fmt.Scan(&age); err != nil {
    fmt.Println("读取失败", err)
} else {
    fmt.Println(age) // 输出输入的整数
}
```

调用者也可以使用返回整数的包装函数。

```go
func readAge() (int, error) {
    var age int
    _, err := fmt.Scan(&age) // Scan 仍需要地址
    return age, err
}
```

```go
age, err := readAge()
if err != nil {
    fmt.Println("读取失败", err)
} else {
    fmt.Println(age)
}
```

### 选择原则

| 场景 | 建议 |
| --- | --- |
| 普通计算 | 优先使用 `int` 返回新值 |
| 可选配置、JSON 字段 | 优先考虑 `*int`，区分未设置和 0 |
| API 要求地址 | 使用 `*int`，例如 `fmt.Scan(&age)` |
| 修改调用者的变量 | 按需使用 `*int`，也可返回新值并赋回 |

例如重试次数中，`nil` 可表示使用默认值，指向 0 可表示不重试，指向 3 可表示重试 3 次。读取前先检查是否为 `nil`。

## 哪些场景更建议用 *int ？

| 场景 | 推荐程度 | 原因 |
|---|---|---|
| 可选配置参数 | 高 | `nil` 表示未设置，`0` 表示明确设置为 0 |
| JSON 请求字段 | 高 | 可以区分数字 0 和缺失或 `null` |
| API 要求传入地址 | 高 | 例如 `fmt.Scan(&age)` |
| 函数需要修改原变量 | 按需 | 可以通过指针直接修改 |
| 普通整数计算 | 低 | 使用 `int` 返回值更简单 |