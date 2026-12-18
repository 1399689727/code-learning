# Go 结构体与指针


先理解结构体值和指针的关系，再看方法、复制和接口。各代码片段独立阅读。类型和方法声明放在函数外，其余语句放在 main 等函数内。

## 1. 符号速查

示例使用下节定义的 Person。每行独立阅读，方法声明放在函数外，其余语句放在 main 等函数内。打印需要导入 fmt。图中使用等宽字符表示指向或复制关系。省略号表示姓名内容见右侧例子。

| 写法 | 含义与图示                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                  | 例子 |
| --- |----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------| --- |
| `Person{}` | 创建结构体值<br>p 是结构体变量，Person 是结构体变量<br><code>p&nbsp;(Person)<br>+------------------+<br>&#124;&nbsp;Name&nbsp;=&nbsp;&quot;&quot;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&#124;<br>&#124;&nbsp;Age&nbsp;=&nbsp;0&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&#124;<br>+------------------+</code>                                                                                                                                                                                                                                                                                                                                                                                                                                                                 | `p := Person{} // 创建零值结构体`<br>`fmt.Println(p.Name) // 输出空字符串` |
|  `&Person{}` | 创建结构体并取得指针<br>ptr 是指针变量，它保存一个指针值<br><code>ptr&nbsp;(*Person)&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;new&nbsp;object&nbsp;(Person)<br>+------------------+&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;+------------------+<br>&#124;&nbsp;address&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&#124;----&gt;&#124;&nbsp;Name&nbsp;=&nbsp;...&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&#124;<br>&#124;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&#124;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&#124;&nbsp;Age&nbsp;=&nbsp;25&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&#124;<br>+------------------+&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;+------------------+</code>                                        | `ptr := &Person{Name: "张三", Age: 25} // 创建结构体指针`<br>`fmt.Println(ptr.Name) // 输出 张三`  |
| `*Person` | *Person 是指针类型，表示指向 Person 结构体的指针<br>是 ptr 的类型<br><code>ptr&nbsp;(*Person)<br>[&nbsp;nil&nbsp;]<br>[&nbsp;address&nbsp;]&nbsp;---&gt;&nbsp;[&nbsp;Person&nbsp;]</code>                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                  | `var ptr *Person // 声明指针，初始为 nil`<br>`ptr = &Person{Name: "张三", Age: 25} // 保存地址`<br>`fmt.Println(ptr.Name) // 输出 张三` |
|  `&p` | &p 取地址表达式，结果是指针值，类型为 *Person<br>结果是指针值，就是执行 &p 后，得到的是 p 的地址<br> ptr 指针变量，保存 &p 得到的指针值<br><code>ptr&nbsp;(*Person)&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;p&nbsp;(Person)<br>+------------------+&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;+------------------+<br>&#124;&nbsp;address&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&#124;----&gt;&#124;&nbsp;Name&nbsp;=&nbsp;...&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&#124;<br>&#124;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&#124;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&#124;&nbsp;Age&nbsp;=&nbsp;25&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&#124;<br>+------------------+&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;+------------------+</code> | `p := Person{Name: "张三", Age: 25} // 创建结构体值`<br>`ptr := &p // 获取 p 的地址`<br>`fmt.Println(ptr.Name) // 输出 张三`  |
| `*ptr` | ptr：保存 p 地址的指针变量<br>*ptr：解引用，访问 ptr 指向的变量 p<br><code>ptr&nbsp;---&gt;&nbsp;p&nbsp;(Person)<br>&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;Name,&nbsp;Age<br>value&nbsp;:=&nbsp;*ptr&nbsp;&nbsp;(copy)<br>value&nbsp;(Person)<br>&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;Name,&nbsp;Age</code>                                                                                                                                                                                                                                                                                                                                                                                                                                                                  | `p := Person{Name: "张三", Age: 25} // 创建结构体值`<br>`ptr := &p // 获取地址`<br>`value := *ptr // 解引用并复制结构体值`<br>`fmt.Println(value.Name) // 输出 张三` |
| `ptr.Name` | ptr 是指针变量，类型是 *Person，保存结构体的地址<br> ptr.Name 通过指针访问字段<br><code>ptr&nbsp;---&gt;&nbsp;Person<br>&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;Name:&nbsp;old&nbsp;-&gt;&nbsp;new<br>ptr.Name&nbsp;=&nbsp;(*ptr).Name</code>                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                      | `ptr := &Person{Name: "张三"} // 创建结构体指针`<br>`ptr.Name = "李四" // 自动解引用并修改姓名`<br>`fmt.Println(ptr.Name) // 输出 李四` |
|  `new(Person)` | 返回指向零值结构体的指针，等同 ptr := &Person{} <br><code>ptr&nbsp;(*Person)&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;new&nbsp;object&nbsp;(Person)<br>+------------------+&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;+------------------+<br>&#124;&nbsp;address&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&#124;----&gt;&#124;&nbsp;Name&nbsp;=&nbsp;&quot;&quot;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&#124;<br>&#124;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&#124;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&#124;&nbsp;Age&nbsp;=&nbsp;0&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&#124;<br>+------------------+&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;+------------------+</code>                   | `ptr := new(Person) // 创建零值结构体指针`<br>`ptr.Name = "张三" // 设置姓名`<br>`fmt.Println(ptr.Name) // 输出 张三`  |
| `(p Person)` | 值接收者，复制结构体的数据，得到一份独立的结构体<br><code>p&nbsp;(Person)&nbsp;---&gt;&nbsp;receiver&nbsp;(Person)<br>&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;copy&nbsp;&nbsp;&nbsp;&nbsp;&#124;<br>&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;v<br>&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;read&nbsp;Name</code>                                                                                                                                                                                                                                                                                                                                           | `func (p Person) Print() {`<br>`    fmt.Println(p.Name) // 输出姓名`<br>`}` |
| `(p *Person)` | 指针接收者，复制指针保存的地址，两个指针指向同一个结构体<br><code>receiver&nbsp;(*Person)&nbsp;---&gt;&nbsp;p&nbsp;(Person)<br>&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;Age:&nbsp;25&nbsp;-&gt;&nbsp;30</code>                                                                                                                                                                                                                                                                                                                                                                                                                                                                                              | `func (p *Person) SetAge(age int) {`<br>`    p.Age = age // 修改原结构体年龄`<br>`}` |

## 2. 结构体值与指针

```go
type Person struct { // 定义人员结构体
    Name string // 姓名字段
    Age  int // 年龄字段
} // 结束当前定义或代码块
```

指针值保存所指对象的地址。指针变量本身也有地址。

```go

p := Person{Name: "张三", Age: 25} // 创建人员结构体值
// 等同于 ptr := &Person{Name: "张三", Age: 25}
// ptr 是指针变量，类型是 *Person
// &p 取地址表达式，结果是指针值，类型为 *Person。 结果是指针值，就是执行 &p 后，得到的是 p 的地址
ptr := &p

value := *ptr // 解引用并复制结构体值。

// 修改 ptr 指向的对象的值，不会修改复制结构体 value 的值

fmt.Println(value.Name) // 输出副本的姓名，张三
ptr.Name = "李四" // 通过指针修改原结构体姓名
fmt.Println(p.Name) // 输出原结构体姓名，李四
fmt.Println(value.Name) // 输出副本的姓名，张三


```


```text
p（Person）              ptr（*Person）
┌──────────────────┐     ┌────────────┐
│ Name = "李四"    │◀──── │ p 的地址    │
│ Age  = 25        │     └────────────┘
└──────────────────┘

value（Person）
┌──────────────────┐
│ Name = "张三"    │
│ Age  = 25        │
└──────────────────┘
```

- `Person{}` 创建零值结构体。
- `&Person{Name: "张三"}` 创建结构体并获取指针。
- `new(Person)` 返回指向零值结构体的指针。
- `&p` 获取已有变量的地址，`*ptr` 访问指针指向的值。


## 3. 指针值与对象地址

```go
age := 25        // 创建整数变量
ptr := &age      // 保存 age 的地址
fmt.Println(ptr) // 输出地址，实际地址每次可能不同
fmt.Println(*ptr) // 读取 age，输出 25
fmt.Println(&ptr) // 输出指针变量 ptr 自己的地址
```

假设 `age` 的地址为 `0x1000`。

```text
ptr（*int）                  age（int）
┌────────────────┐          ┌────────────────┐
│ 值 = 0x1000    │─────────→│ 值 = 25        │
└────────────────┘          └────────────────┘
                             地址 = 0x1000
```

| 表达式 | 示例中的值 |
| --- | --- |
| `age` | 25 |
| `&age` | 0x1000 |
| `ptr` | 0x1000 |
| `*ptr` | 25 |
| `&ptr` | ptr 自己的地址，与 ptr 保存的地址不同 |

```go
fmt.Println(ptr == &age) // true，指针保存 age 的地址
fmt.Println(*ptr == age) // true，解引用得到 age 的值
```

图中的地址仅用于说明关系。

## 4. 解引用与字段访问

解引用是通过指针访问其指向的值。

指针解引用的规则：

- 结构体指针访问字段时，可以直接写 ptr.Name。
- 读取或修改指针指向的整个值时，使用 `*ptr`。
- 数组指针支持直接索引和切片。
- 指针接收者方法可以对可寻址的结构体值自动取地址。

**自动解引用**：访问结构体指针的字段时，Go 自动通过指针访问结构体。
**显式解引用**：你自己写 *，通过指针访问它指向的数据。

例子：

```go

// 例子 1
ptr := &Person{Name: "张三", Age: 25}

fmt.Println(ptr.Name)         // 自动解引用
fmt.Println((*ptr).Name)      // 显式解引用

// 例子 2
age := 25
intPtr := &age    // 获取 age 的地址
// intPtr 保存 age 的地址

fmt.Println(*intPtr) // 显式解引用，输出 25
*intPtr = 30         // 通过指针修改 age
fmt.Println(age)  // 输出 30
```

```text
ptr（*int）                   age（int）
┌────────────────┐           ┌────────────────┐
│ 地址 = 0x1000  │──────────→│ 值 = 25 → 30   │
└────────────────┘           └────────────────┘
        │                              ▲
        └──────── *ptr ────────────────┘
                显式解引用
```

例子 3:

```go
state := &learningState{} // 创建状态结构体并获取指针
(*state).plan = []string{"Go"} // 显式解引用后设置计划，显式解引用
```

Go 允许简写为

```go
state.plan = []string{"Go"} // 通过指针设置计划，自动解引用
```

### 修改指针与修改对象

```go
age := 25          // 创建整数变量
ptr := &age        // 保存 age 的地址
*ptr = 30          // 修改 age
ptr = nil          // 清空指针，age 仍是 30
fmt.Println(age)   // 输出 30
// *ptr = 40        // 空指针不能解引用，会 panic
```

数组指针可以直接索引或切片，例如 `*[3]int` 类型的变量 `p` 可以写 `p[0]`、`p[:]`。整数指针读取整数时需要写 `*ptr`。

## 5. 值传递与指针传递

Go 的参数按值传递。传入指针时，复制的是地址，函数可以通过地址修改原对象。

```go
func updateValue(p Person) { // 接收结构体值
    p.Age = 30 // 设置年龄
} // 结束当前定义或代码块

func updatePointer(p *Person) { // 接收结构体指针
    p.Age = 30 // 设置年龄
} // 结束当前定义或代码块
```

```go
p := Person{Name: "张三", Age: 25} // 创建人员结构体值
updateValue(p) // 传入结构体副本
fmt.Println(p.Age) // 输出当前年龄，25
updatePointer(&p) // 传入结构体地址
fmt.Println(p.Age) // 输出当前年龄，30
```

## 6. 方法与接收者

接收者写在 `func` 和方法名之间。它决定方法得到结构体值还是指针。

### 值接收者

```go
func (p Person) Print() { // 接收 Person 值的副本
    fmt.Println(p.Name) // 输出副本中的姓名
} // 结束方法
```

值接收者得到结构体副本。修改副本的普通字段不会改变原结构体；切片、映射和指针字段仍可能指向共享数据。

### 指针接收者

```go
func (p *Person) SetAge(age int) { // 接收 Person 指针的副本
    p.Age = age // 通过指针修改原结构体的年龄
} // 结束方法
```

### 为什么 p.SetAge(30) 等价于 (&p).SetAge(30)

先创建一个结构体值，再调用方法。

```go
p := Person{Name: "张三", Age: 25} // 创建 Person 值
p.SetAge(30) // Go 自动获取 p 的地址，调用指针接收者方法
fmt.Println(p.Age) // 输出 30
```

可以把调用写成下面这样。两种调用选择一种即可。

```go
(&p).SetAge(30) // 显式获取 p 的地址，再调用 SetAge
```

```text
p（Person）                      &p（*Person）
┌─────────────────────┐          ┌──────────────────┐
│ Name = "张三"       │◀─────────│ 保存 p 的地址    │
│ Age  = 25 → 30      │          └─────────┬────────┘
└─────────────────────┘                    │
          ▲                                │ 传给 SetAge
          │                                ▼
          └──── 方法内 p.Age = age，age = 30
```

方法里的 `p` 是接收者变量，类型为 `*Person`。它保存调用者结构体的地址，因此 `p.Age = age` 会修改调用者的年龄。

如果变量本身已经是指针，可以直接调用。

```go
ptr := &Person{Name: "张三", Age: 25} // 创建人员指针
ptr.SetAge(30) // ptr 已是 *Person
fmt.Println(ptr.Age) // 输出 30
```

只有可寻址的值才能自动取地址。例如切片元素可以调用指针接收者方法，映射元素不能直接调用。

```go
people := map[string]Person{"001": {Name: "张三", Age: 25}} // 创建映射
// people["001"].SetAge(30) // 编译失败，映射元素不可寻址
person := people["001"] // 取出结构体副本
person.SetAge(30) // Go 自动获取 person 的地址
people["001"] = person // 将修改后的值写回
fmt.Println(people["001"].Age) // 输出 30
```

## 7. 组合、切片与映射

```go
type Team struct { // 定义团队结构体
    Leader *Person // 保存负责人指针
} // 结束当前定义或代码块
```

```go
team := Team{Leader: &Person{Name: "张三"}} // 创建团队和负责人
team.Leader.Name = "李四" // 修改负责人姓名
fmt.Println(team.Leader.Name) // 输出负责人姓名，李四
```

字段也可以声明为 `Leader Person`，用于保存结构体值。嵌入类型时可以直接访问提升的字段和方法，例如 `type Employee struct { Person; Salary int }`。

结构体复制时，切片和映射字段可能继续共享底层数据。

```go
a := learningState{ // 创建带映射的状态
    files: map[string]string{"guide.md": "原内容"}, // 初始化映射
} // 结束当前定义或代码块
b := a // 复制结构体字段
b.files["guide.md"] = "新内容" // 修改共享映射
fmt.Println(a.files["guide.md"]) // 输出原状态中共享映射的内容，新内容
```

需要独立的映射时，创建新映射并复制条目。

```go
copyFiles := make(map[string]string, len(a.files)) // 创建新映射
for path, content := range a.files { // 遍历原映射
    copyFiles[path] = content // 复制映射条目
} // 结束当前定义或代码块
```

完整深拷贝还需处理切片、指针及嵌套的可变数据。

## 8. 接口与指针

接口规定需要哪些方法。结构体值或指针的方法集包含接口要求的全部方法时，就可以赋给该接口。

### 方法集决定能否赋值

沿用第 6 节的 `Person`、`Print` 和 `SetAge`。

| 类型 | `Print()`（值接收者） | `SetAge(int)`（指针接收者） |
| --- | --- | --- |
| `Person` | 有 | 无 |
| `*Person` | 有 | 有 |

### 用接口调用方法

下面的完整示例可以单独运行。

```go
package main

import "fmt"

type Person struct { // 定义人员结构体
    Name string // 姓名
    Age  int    // 年龄
}

func (p Person) Print() { // 值接收者，读取结构体副本
    fmt.Println(p.Name, p.Age) // 输出姓名和年龄
}

func (p *Person) SetAge(age int) { // 指针接收者，访问原结构体
    p.Age = age // 修改原对象年龄
}

type Printable interface { // 要求 Print 方法
    Print()
}

type Named interface { // 要求 SetAge 方法
    SetAge(int)
}

func main() {
    person := Person{Name: "张三", Age: 25} // 创建结构体值

    var printable Printable = person // Person 有 Print 方法，赋值时复制结构体
    printable.Print() // 输出 张三 25

    var named Named = &person // *Person 有 SetAge 方法，接口保存指针值
    named.SetAge(30) // 通过指针修改 person
    fmt.Println(person.Age) // 输出 30

    var fromPointer Printable = &person // *Person 也有 Print 方法
    fromPointer.Print() // 输出 张三 30

    // var invalid Named = person // 编译失败，Person 的方法集没有 SetAge
    person.SetAge(40) // person 可寻址，调用时 Go 自动取地址
    fmt.Println(person.Age) // 输出 40
}
```

```text
printable   ──→ Person 副本（年龄 25）
named       ──→ &person ──→ person（年龄 30 → 40）
fromPointer ──→ &person ──→ 同一个 person
```

`person.SetAge(40)` 等价于显式调用 `(&person).SetAge(40)`。自动取地址只适用于可寻址的值。接口赋值仍检查类型的方法集，所以 `var named Named = person` 不能通过编译。

## 9. 常见易错点

### 空指针访问

```go
var p *Person // 声明空指针
// fmt.Println(p.Name) // 会 panic
if p != nil { // 检查指针是否非空
    fmt.Println(p.Name) // 输出原结构体姓名
} // 结束当前定义或代码块
```

先确认指针指向有效对象。

### 类型与地址混淆

```go
var ptr *Person // 声明人员指针，初始为 nil
ptr = &Person{Name: "张三"} // 创建人员并赋给指针
```

`*Person` 是类型写法，`&Person{...}` 创建指针值。`&Person` 不能用于声明字段类型。

### 对 nil map 写入

```go
state := &learningState{files: make(map[string]string)} // 创建状态结构体并获取指针
state.files["guide.md"] = "学习指南" // 写入文件正文
```

只创建结构体指针时，map 字段仍为 nil。写入前需要用 `make` 或映射字面量初始化。

### 复制切片后修改共享数据

```go
a := []string{"Go"} // 创建字符串切片
b := a // 复制切片值，底层数组仍共享
b[0] = "Python" // 修改第一个元素
fmt.Println(a[0]) // 输出原切片的第一个元素，Python
```

切片赋值可能共享底层数组。需要独立元素时可使用 `append([]string(nil), a...)`。映射需要单独创建并复制。

### 指针赋值共享对象

```go
a := &Person{Name: "张三"} // 创建人员指针
b := a // 复制指针值，仍指向同一对象
b.Name = "李四" // 通过共享指针修改姓名
fmt.Println(a.Name) // 输出原指针指向的姓名，李四
```

两个指针指向同一对象。需要独立的结构体值时可写 `copyValue := *a`，其中引用字段仍需按需复制。

### 接口中的空指针

```go
var ptr *Person // 声明空人员指针
var named Named = ptr // 将带类型的空指针赋给接口
fmt.Println(named == nil) // 判断接口是否为空，false
```

接口保存了类型 `*Person` 和 nil 指针值。需要判断底层指针时，应在赋给接口前检查。

### 并发修改共享状态

多个 goroutine 同时读写同一对象时可能发生数据竞争。使用互斥锁等同步机制保护共享数据，或让单个 goroutine 负责更新。

## 10. 在 StateGraph 中使用

项目的 `internal/app/learn/learning_graph.go` 使用 `LearningState` 保存学习流程状态。

```go
state := LearningState{RequestedPath: projectPath} // 创建状态值
initial := trpcgraph.State{stateKey: &state} // 将状态地址放入图的状态映射
```

上面是简化示意。实际代码通过执行器传入状态，并从节点收到的映射中取回指针。

```go
current, ok := trpcgraph.GetStateValue[*LearningState](values, stateKey) // 读取状态指针
if !ok || current == nil { // 检查状态是否存在
    return nil, errors.New("学习工作流状态缺失") // 停止当前节点
}
```

图的状态字段设置了 `DisableDeepCopy: true`，节点可以共享同一个状态指针。项目限制执行器并发为 1，避免多个节点同时修改共享状态。
