# 测试样本

这些是真实容器/编码的小样本，用于验证「内嵌 ffmpeg 能解出画面」与容器识别。
浏览器（Safari/Chrome）**不能**解码前三个的内层编码，这正是需要内嵌解码器的证据。

| 文件 | 来源 | 容器 / 视频 / 音频 | 说明 |
|---|---|---|---|
| `mkv.mkv` | `github.com/wailsapp/mimetype@v1.4.1/testdata` | Matroska / MPEG-4 ASP / AAC 6ch | **没有 Cues 索引** → 不能拖动进度（回归用） |
| `mkv_cues.mkv` | 由 `mkv.mkv` 用 ffmpeg 重封装生成 | Matroska（带 Cues）/ 同上 | 验证「带索引的 mkv 可以 seek」 |
| `avi.avi` | 同上 mimetype 包 | AVI / MPEG-4 Part 2（packed B-frames）/ mp3 | 老编码 + 老容器 |
| `flv.flv` | 同上 mimetype 包 | FLV / Sorenson H.263 / mp3 | 浏览器完全不支持 |

`mkv_cues.mkv` 是派生物（不是下载的原始样本）：只把同样的码流重新封装成带索引的 mkv，
用来覆盖「常见的 mkv 是能拖进度条的」这条路径。生成方式记录在 `specs/003/spec.md`。
