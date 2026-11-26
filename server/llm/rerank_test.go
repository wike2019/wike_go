package llm

import "testing"

func TestRerankEndpoint(t *testing.T) {
	native := "/api/v1/services/rerank/text-rerank/text-rerank"
	cases := map[string]string{
		"https://dashscope.aliyuncs.com/compatible-mode/v1":                   "https://dashscope.aliyuncs.com" + native,
		"https://dashscope.aliyuncs.com":                                      "https://dashscope.aliyuncs.com" + native,
		"https://llm-abc.cn-beijing.maas.aliyuncs.com/compatible-mode/v1":     "https://llm-abc.cn-beijing.maas.aliyuncs.com" + native,
		"https://dashscope.aliyuncs.com/compatible-api/v1/reranks":            "https://dashscope.aliyuncs.com/compatible-api/v1/reranks",
		"https://api.siliconflow.cn/v1":                                       "https://api.siliconflow.cn/v1/rerank",
		"http://127.0.0.1:8080/v1/rerank":                                     "http://127.0.0.1:8080/v1/rerank",
		"https://dashscope.aliyuncs.com/api/v1/services/rerank/text-rerank/x": "https://dashscope.aliyuncs.com/api/v1/services/rerank/text-rerank/x",
	}
	for base, want := range cases {
		if got := rerankEndpoint(base); got != want {
			t.Errorf("%s => %s, want %s", base, got, want)
		}
	}
}
