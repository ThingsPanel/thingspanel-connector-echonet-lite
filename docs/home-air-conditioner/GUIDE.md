# 三菱电机家用空调：优先局域网直连 ECHONET Lite（1.1.1）

**适用范围：** 三菱电机部分家用空调，先确认 Wi-Fi 模块完整型号与当地官方 App 的 ECHONET Lite 设置入口；已有兼容模块无需 Home Assistant 或新增网关。

**安装状态（2026-12-31 核验）：** 1.1.1 已取得资源中心审批回执，官网正式一键安装目录 v117 尚无 ECHONET Lite 条目。请等待正式签名目录更新，不要使用评审包替代正式安装。

**能力与验收：** 可信私网内读取开关状态、模式、设定温度和室温；已通过隔离平台与模拟设备验收，尚未进行实际空调验收，当前不支持下发控制。

## 先用 30 秒选对方案

| 现场条件 | 推荐接入 |
|---|---|
| 已安装 MAC-568IF-E / MAC-578IF-E / MAC-588IF-E，并且所在区域的官方 Wi-Fi Control App 有 Edit Unit → ECHONET Lite | 本地 ECHONET Lite，后续采集无需云账号、Home Assistant 或新增网关 |
| 商用中央空调已启用并获授权的 BACnet 或有匹配确切机型及点表的 Modbus 网关 | 复用 ThingsPanel 已有标准连接器；例如 AE-C400 / EW-C50 需先核实已注册的 BACnet 连接许可 |
| 上述直接或已启用商业标准接口条件均不满足 | 暂无经过验证的直连方案；不要先买新网关或另装 HA（三菱 HA 中转方案已废止），也不要自行切换区域云服务 |

重要：三菱电机新西兰 Wi-Fi Control 的 [官方 ECHONET Lite 说明](https://mitsubishi-electric.co.nz/wifi/learn_echonet.aspx) 明确兼容上述三个接口型号；实际还需确认完整后缀、区域 App、固件及设置入口。欧洲 MELCloud Home [设备接口说明](https://www.melcloud.com/en/products/residential-melcloud-home/melcloud-home-wi-fi-devices) 的 MAC-597IF-E 要求互联网连接，不能据此推定支持同样的局域网接口。商用控制器 [官方目录](https://www.mitsubishielectric.com/bu/air-conditioning-systems/products/pdf/ae-c400_catalog.pdf#page=6) 有 BACnet 许可要求；没有针对该机型的真实接口与点表就不要猜测。不是全部三菱型号的通用插件。

## 连接（原版 CE 1.4.10 实验环境已验证）

1. 在已合法安装及配置的兼容 Wi-Fi Control App 中打开 Edit Unit 的 ECHONET Lite；记录空调的局域网 IP，建议路由器设置 DHCP 地址保留，勿暴露到公网。
2. 待正式一键安装目录包含 ECHONET Lite 1.1.1 后，在 ThingsPanel 安装该版本（资源中心审批已取得回执；不是当前 v117 的可一键安装项）。在服务接入点选择“家庭空调（ECHONET Lite）”并填写 IP。通常实例号保留默认 1；可选设备名称；唯一编号空调可留空，由平台服务接入点命名空间区分设备（已有绑定沿用原编号）。一台空调对象一个接入点，不需要复制云凭据。
3. 发现后绑定已上架的[家庭空调 ECHONET Lite 局域网直连物模型](https://r.thingspanel.cn/marketplace/8bba2fd8-d38b-468f-8fe6-25509acfe800)。应出现以下四个真实字段；对照机身状态及独立温度读数。空调没有响应时，先查部署网络和防火墙、是否启用协议及实际实例号，不要先重置设备。
4. 每 30 秒采集。设备不提供测量/温度无效时省略相应点，不制造读数。协议未提供设备采样时间，平台记录采集时间；不要将老值等同于仍然有效。

| 标识 | 含义 | 类型 |
|---|---|---|
| power_on | 空调运行开关 | 布尔 |
| mode | auto/cool/heat/dry/fan/other | 字符串 |
| target_temperature_c | 当前模式设定温度 °C | 整数 |
| room_temperature_c | 实测室温 °C | 整数 |

兼容原智能电表：默认仍为低压表，原 host/source_id/instance、remote_id、设备编号算法及 E7 字段不变。新版新发现携带外部编号用于平台绑定判定；不要为了升级删除历史设备。旧版公开1.0.0镜像因 OCI labels 被原版 Agent 拒绝新装；旧绑定显示缺陷已提交独立修复候选。旧 1.0.0 精确应用字节经实验专用无 labels 衍生镜像 → 已批准 1.1.0 的隔离原地升级通过：保留安装 ID、旧设备 ID、原配置及历史、产生新遥测。原公开1.0.0镜像无法按旧 Agent 策略新装；不能把实验衍生镜像作为生产制品。原旧绑定显示标志与旧系统一致，另有底座修复候选；勿删除设备或历史。[升级验收](https://github.com/ThingsPanel/thingspanel-connector-echonet-lite/actions/runs/52502282246)。

## 正式发布与实测范围

- 插件[资源中心 1.1.1](https://r.thingspanel.cn/marketplace/plugins/device/echonet-lite)，镜像固定摘要 sha256:8346d3519a68910adf725c74f0029b232ae237212cbfdbaac064726160a63932。
- [精确公开镜像原版 CE 1.4.10 隔离安装验收](https://github.com/ThingsPanel/thingspanel-connector-echonet-lite/actions/runs/52504455787)通过电表和空调绑定、实时/历史、在线及解绑，模型[原版跨租户导入验收](https://github.com/ThingsPanel/thingspanel-connector-echonet-lite/actions/runs/52498812489)通过，均为合成设备，非现场实机。

## 控制与限制

开关、模式、设定温度的协议实现为独立新 GET 回读确认，不把 SetC ACK 当作成功。房间测温是测量值，并非可写字段。正式 CE 1.4.9 缺少命令 owner 权限契约，控制默认关闭；只有未来正式支持该接口、通过现场适配器及模型的安全范围验证后才发布对应控制物模型。当前不支持任意模式、保护参数、热泵或商用集中控制。不要为了测试绕过授权、修改 Agent 权限或添加外部网络暴露。

## 现场验收单

- 已安装设备完整型号、Wi-Fi 接口后缀、App 区域/版本、固件、ECHONET Lite 开关是否存在。
- 设备/容器在可信私网可达，UDP/3610 请求及回复路由正确；无公网发布；若 IPv6 link-local 在容器网络不可达，先核实现场网关/网络。
- 原现场绑定 ID、原历史记录是否保留；接入后四项可用值与实际设备一致。
- 若正式支持控制，核对室内机支持的模式/最小最大设定温度、租户设备授权及开关/模式/设定温度回读；若回读不一致即失败，不重试物理写入。不声称已经实物验收。
