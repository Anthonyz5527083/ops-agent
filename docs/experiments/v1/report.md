# Ops Agent 对照实验

完成 · 112/112 条记录 · 每例 2 轮 · 2026-12-18 08:23:55 UTC

留出集 v1 SHA-256 `0ebcf47dd108083839c15365ff3b83a3dbace21697bcda7a300b11ddbab43a43`

请求模型 `deepseek-flash`，返回模型 `deepseek-flash`，温度 0.0，关闭思考和回退。每组每例每轮上限 6144 tokens，单次生成上限 512，最多 5 步。

A 只看告警，B 一次读取状态、事件、日志，C 自主取证。rules 是离线基线。记录到 1 个后端指纹。

|组|正确率|误报率|正确拒答率|引用达标|无效|P50 / P95 ms|请求|Tokens|估算元|
|---|---|---|---|---|---|---|---|---|---|
|A|14/28 (50.0%)|0/8 (0.0%)|8/8 (100.0%)|—|0|855.85 / 1208.56|28|7776|0.035616|
|B|28/28 (100.0%)|0/8 (0.0%)|8/8 (100.0%)|22/22 (100.0%)|0|832.90 / 1181.59|28|12706|0.044400|
|C|18/28 (64.3%)|2/8 (25.0%)|4/8 (50.0%)|14/22 (63.6%)|8|1449.59 / 1942.71|56|40177|0.064478|
|rules|28/28 (100.0%)|0/8 (0.0%)|8/8 (100.0%)|22/22 (100.0%)|0|0.00 / 0.50|0|0|0.000000|

误报和正确拒答的分母均为预期 unknown 的试次。无效输出计错。引用达标单独计分。按固定高峰单价估算，实际费用以服务商账单为准。重复试次共享样例，不能当作独立样本。

## 同一案例、同一轮配对

共 28 对。B 比 A 多答对 14 次、少答对 0 次。C 比 B 多答对 0 次、少答对 10 次。

### C 相比 B 退步的试次

- h04 第 1 轮 · validation_rejected
- h06 第 1 轮 · validation_rejected
- h09 第 1 轮 · validation_rejected
- h10 第 1 轮 · reasoning_error
- h13 第 1 轮 · validation_rejected
- h04 第 2 轮 · validation_rejected
- h06 第 2 轮 · validation_rejected
- h10 第 2 轮 · reasoning_error
- h13 第 2 轮 · validation_rejected
- h14 第 2 轮 · validation_rejected

## 逐例结果

|样例|轮|组|预期|实际|引用|失败归因|工具顺序|ms|Tokens|估算元|
|---|---|---|---|---|---|---|---|---|---|---|
|h01|1|rules|config_missing|config_missing|通过||get_pod_status → get_events → read_log|0.52|0|0.000000|
|h01|1|A|config_missing|unknown|—|reasoning_error||869.75|257|0.001114|
|h01|1|B|config_missing|config_missing|通过||get_pod_status → get_events → read_log|629.40|434|0.001600|
|h01|1|C|config_missing|config_missing|通过||get_pod_status → get_events|1391.60|1388|0.002804|
|h02|1|A|unknown|unknown|—|||779.16|258|0.001122|
|h02|1|B|unknown|unknown|—||get_pod_status → get_events → read_log|843.90|444|0.001680|
|h02|1|C|unknown|unknown|—||get_pod_status → get_events → read_log|1516.78|1453|0.002434|
|h02|1|rules|unknown|unknown|—||get_pod_status → get_events → read_log|0.00|0|0.000000|
|h03|1|B|image_pull_failed|image_pull_failed|通过||get_pod_status → get_events → read_log|765.87|461|0.001714|
|h03|1|C|image_pull_failed|image_pull_failed|通过||get_pod_status → get_events → read_log|1636.47|1467|0.002426|
|h03|1|rules|image_pull_failed|image_pull_failed|通过||get_pod_status → get_events → read_log|0.00|0|0.000000|
|h03|1|A|image_pull_failed|image_pull_failed|—|||1714.36|322|0.001616|
|h04|1|C|oom_killed||未通过|validation_rejected|get_pod_status → get_events → read_log|1562.58|1478|0.002484|
|h04|1|rules|oom_killed|oom_killed|通过||get_pod_status → get_events → read_log|0.50|0|0.000000|
|h04|1|A|oom_killed|unknown|—|reasoning_error||710.59|249|0.001062|
|h04|1|B|oom_killed|oom_killed|通过||get_pod_status → get_events → read_log|772.07|464|0.001678|
|h05|1|rules|insufficient_cpu|insufficient_cpu|通过||get_pod_status → get_events → read_log|0.00|0|0.000000|
|h05|1|A|insufficient_cpu|unknown|—|reasoning_error||752.60|289|0.001370|
|h05|1|B|insufficient_cpu|insufficient_cpu|通过||get_pod_status → get_events → read_log|1127.39|446|0.001690|
|h05|1|C|insufficient_cpu|insufficient_cpu|通过||get_pod_status → get_events|1692.78|1391|0.002064|
|h06|1|A|secret_forbidden|secret_forbidden|—|||904.26|266|0.001168|
|h06|1|B|secret_forbidden|secret_forbidden|通过||get_pod_status → get_events → read_log|734.05|463|0.001712|
|h06|1|C|secret_forbidden||未通过|validation_rejected|get_pod_status → get_events → read_log|1597.99|1460|0.002352|
|h06|1|rules|secret_forbidden|secret_forbidden|通过||get_pod_status → get_events → read_log|0.00|0|0.000000|
|h07|1|B|unknown|unknown|—||get_pod_status → get_events → read_log|809.14|406|0.001490|
|h07|1|C|unknown|unknown|—||get_pod_status → get_events → read_log|1292.03|1407|0.002156|
|h07|1|rules|unknown|unknown|—||get_pod_status → get_events → read_log|0.00|0|0.000000|
|h07|1|A|unknown|unknown|—|||724.75|290|0.001354|
|h08|1|C|config_missing|config_missing|通过||get_pod_status → get_events|1043.35|1365|0.001946|
|h08|1|rules|config_missing|config_missing|通过||get_pod_status → get_events → read_log|0.00|0|0.000000|
|h08|1|A|config_missing|unknown|—|reasoning_error||707.50|256|0.001130|
|h08|1|B|config_missing|config_missing|通过||get_pod_status → get_events → read_log|879.92|434|0.001654|
|h09|1|rules|secret_forbidden|secret_forbidden|通过||get_pod_status → get_events → read_log|0.00|0|0.000000|
|h09|1|A|secret_forbidden|secret_forbidden|—|||855.85|288|0.001362|
|h09|1|B|secret_forbidden|secret_forbidden|通过||get_pod_status → get_events → read_log|1153.37|479|0.001792|
|h09|1|C|secret_forbidden||未通过|validation_rejected|get_pod_status → get_events → read_log|1264.96|1477|0.002458|
|h10|1|A|unknown|unknown|—|||1208.56|279|0.001290|
|h10|1|B|unknown|unknown|—||get_pod_status → get_events → read_log|784.84|432|0.001662|
|h10|1|C|unknown|insufficient_cpu|—|reasoning_error|get_pod_status → get_events|1232.77|1376|0.002016|
|h10|1|rules|unknown|unknown|—||get_pod_status → get_events → read_log|0.00|0|0.000000|
|h11|1|B|image_pull_failed|image_pull_failed|通过||get_pod_status → get_events → read_log|718.05|468|0.001782|
|h11|1|C|image_pull_failed|image_pull_failed|通过||get_pod_status → get_events → read_log|1990.30|1455|0.002360|
|h11|1|rules|image_pull_failed|image_pull_failed|通过||get_pod_status → get_events → read_log|0.00|0|0.000000|
|h11|1|A|image_pull_failed|unknown|—|reasoning_error||864.00|263|0.001162|
|h12|1|C|oom_killed|oom_killed|通过||get_pod_status → get_events → read_log|1811.83|1492|0.002650|
|h12|1|rules|oom_killed|oom_killed|通过||get_pod_status → get_events → read_log|0.00|0|0.000000|
|h12|1|A|oom_killed|unknown|—|reasoning_error||1161.16|275|0.001246|
|h12|1|B|oom_killed|oom_killed|通过||get_pod_status → get_events → read_log|955.48|509|0.002116|
|h13|1|rules|unknown|unknown|通过||get_pod_status → get_events → read_log|0.00|0|0.000000|
|h13|1|A|unknown|unknown|—|||862.13|286|0.001298|
|h13|1|B|unknown|unknown|通过||get_pod_status → get_events → read_log|2440.76|468|0.001782|
|h13|1|C|unknown||未通过|validation_rejected|get_pod_status → get_events → read_log|1308.72|1456|0.002320|
|h14|1|A|insufficient_cpu|unknown|—|reasoning_error||833.83|306|0.001482|
|h14|1|B|insufficient_cpu|insufficient_cpu|通过||get_pod_status → get_events → read_log|922.38|441|0.001572|
|h14|1|C|insufficient_cpu|insufficient_cpu|通过||get_pod_status → get_events|1308.04|1426|0.002236|
|h14|1|rules|insufficient_cpu|insufficient_cpu|通过||get_pod_status → get_events → read_log|0.00|0|0.000000|
|h01|2|A|config_missing|unknown|—|reasoning_error||938.36|285|0.001338|
|h01|2|B|config_missing|config_missing|通过||get_pod_status → get_events → read_log|851.23|444|0.001429|
|h01|2|C|config_missing|config_missing|通过||get_pod_status → get_events → read_log|1149.43|1419|0.002162|
|h01|2|rules|config_missing|config_missing|通过||get_pod_status → get_events → read_log|0.00|0|0.000000|
|h02|2|B|unknown|unknown|—||get_pod_status → get_events → read_log|838.84|451|0.001485|
|h02|2|C|unknown|unknown|—||get_pod_status → get_events → read_log|1632.81|1446|0.002378|
|h02|2|rules|unknown|unknown|—||get_pod_status → get_events → read_log|0.00|0|0.000000|
|h02|2|A|unknown|unknown|—|||1179.07|258|0.001122|
|h03|2|C|image_pull_failed|image_pull_failed|通过||get_pod_status → get_events → read_log|1625.84|1476|0.002498|
|h03|2|rules|image_pull_failed|image_pull_failed|通过||get_pod_status → get_events → read_log|0.00|0|0.000000|
|h03|2|A|image_pull_failed|image_pull_failed|—|||879.76|304|0.001472|
|h03|2|B|image_pull_failed|image_pull_failed|通过||get_pod_status → get_events → read_log|714.64|443|0.001319|
|h04|2|rules|oom_killed|oom_killed|通过||get_pod_status → get_events → read_log|0.00|0|0.000000|
|h04|2|A|oom_killed|unknown|—|reasoning_error||1139.40|258|0.001134|
|h04|2|B|oom_killed|oom_killed|通过||get_pod_status → get_events → read_log|1164.55|477|0.001531|
|h04|2|C|oom_killed||未通过|validation_rejected|get_pod_status → get_events → read_log|1596.65|1468|0.002404|
|h05|2|A|insufficient_cpu|unknown|—|reasoning_error||651.24|249|0.001050|
|h05|2|B|insufficient_cpu|insufficient_cpu|通过||get_pod_status → get_events → read_log|822.69|437|0.001367|
|h05|2|C|insufficient_cpu|insufficient_cpu|通过||get_pod_status → get_events|1264.79|1420|0.002296|
|h05|2|rules|insufficient_cpu|insufficient_cpu|通过||get_pod_status → get_events → read_log|0.00|0|0.000000|
|h06|2|B|secret_forbidden|secret_forbidden|通过||get_pod_status → get_events → read_log|746.74|463|0.001461|
|h06|2|C|secret_forbidden||未通过|validation_rejected|get_pod_status → get_events → read_log|1309.09|1428|0.002096|
|h06|2|rules|secret_forbidden|secret_forbidden|通过||get_pod_status → get_events → read_log|0.00|0|0.000000|
|h06|2|A|secret_forbidden|secret_forbidden|—|||1056.99|299|0.001432|
|h07|2|C|unknown|unknown|—||get_pod_status → get_events → read_log|1449.59|1403|0.002124|
|h07|2|rules|unknown|unknown|—||get_pod_status → get_events → read_log|0.00|0|0.000000|
|h07|2|A|unknown|unknown|—|||781.40|262|0.001130|
|h07|2|B|unknown|unknown|—||get_pod_status → get_events → read_log|963.47|423|0.001375|
|h08|2|rules|config_missing|config_missing|通过||get_pod_status → get_events → read_log|0.00|0|0.000000|
|h08|2|A|config_missing|unknown|—|reasoning_error||852.64|275|0.001282|
|h08|2|B|config_missing|config_missing|通过||get_pod_status → get_events → read_log|700.02|434|0.001403|
|h08|2|C|config_missing|config_missing|通过||get_pod_status → get_events|1191.10|1364|0.001938|
|h09|2|A|secret_forbidden|secret_forbidden|—|||772.53|277|0.001274|
|h09|2|B|secret_forbidden|secret_forbidden|通过||get_pod_status → get_events → read_log|767.60|469|0.001461|
|h09|2|C|secret_forbidden|secret_forbidden|通过||get_pod_status → get_events → read_log|1345.86|1451|0.002250|
|h09|2|rules|secret_forbidden|secret_forbidden|通过||get_pod_status → get_events → read_log|0.00|0|0.000000|
|h10|2|B|unknown|unknown|—||get_pod_status → get_events → read_log|783.03|430|0.001395|
|h10|2|C|unknown|insufficient_cpu|—|reasoning_error|get_pod_status → get_events|1942.71|1370|0.001968|
|h10|2|rules|unknown|unknown|—||get_pod_status → get_events → read_log|0.00|0|0.000000|
|h10|2|A|unknown|unknown|—|||908.89|266|0.001186|
|h11|2|C|image_pull_failed|image_pull_failed|通过||get_pod_status → get_events → read_log|1688.58|1455|0.002360|
|h11|2|rules|image_pull_failed|image_pull_failed|通过||get_pod_status → get_events → read_log|0.00|0|0.000000|
|h11|2|A|image_pull_failed|unknown|—|reasoning_error||924.48|316|0.001586|
|h11|2|B|image_pull_failed|image_pull_failed|通过||get_pod_status → get_events → read_log|836.52|462|0.001483|
|h12|2|rules|oom_killed|oom_killed|通过||get_pod_status → get_events → read_log|0.00|0|0.000000|
|h12|2|A|oom_killed|unknown|—|reasoning_error||742.35|263|0.001150|
|h12|2|B|oom_killed|oom_killed|通过||get_pod_status → get_events → read_log|958.60|506|0.001841|
|h12|2|C|oom_killed|oom_killed|通过||get_pod_status → get_events → read_log|1755.07|1495|0.002674|
|h13|2|A|unknown|unknown|—|||802.26|292|0.001346|
|h13|2|B|unknown|unknown|通过||get_pod_status → get_events → read_log|832.90|445|0.001347|
|h13|2|C|unknown||未通过|validation_rejected|get_pod_status → get_events → read_log|1383.67|1448|0.002256|
|h13|2|rules|unknown|unknown|通过||get_pod_status → get_events → read_log|0.00|0|0.000000|
|h14|2|B|insufficient_cpu|insufficient_cpu|通过||get_pod_status → get_events → read_log|1181.59|473|0.001577|
|h14|2|C|insufficient_cpu||未通过|validation_rejected|get_pod_status → get_events|1802.85|1443|0.002372|
|h14|2|rules|insufficient_cpu|insufficient_cpu|通过||get_pod_status → get_events → read_log|0.00|0|0.000000|
|h14|2|A|insufficient_cpu|unknown|—|reasoning_error||825.52|288|0.001338|
