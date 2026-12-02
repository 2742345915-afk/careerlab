// Package codingprotocol contains the server-owned registry of executable
// coding exercises. Catalog payloads can select and describe these entries,
// but cannot supply drivers, tests, comparators, or resource policies.
package codingprotocol

import (
	"sort"
	"strings"

	"careerlab/server/internal/platform/judge"
)

const ComparatorIntegerExact = "json-integer-exact-v1"

type Example struct {
	Input  []int `json:"input"`
	Output int   `json:"output"`
}

type Definition struct {
	ID                 string
	Version            string
	Title              string
	Statement          string
	Constraints        []string
	Topics             []string
	Difficulty         string
	FunctionName       string
	SampleTestSet      string
	FormalTestSet      string
	ComparatorVersion  string
	Limits             judge.Limits
	Examples           []Example
	SampleTests        []judge.Test
	FormalTests        []judge.Test
	GoTemplate         string
	JavaScriptTemplate string
	GoDriver           string
	JavaScriptDriver   string
}

const candidateMarker = "/*{{CANDIDATE_CODE}}*/"

var definitions = map[string]Definition{
	"original-missing-integer": {
		ID: "original-missing-integer", Version: "problem-v1", Title: "找到缺失的最小非负整数",
		Statement:   "给定一个包含非负整数的数组，返回没有出现在数组中的最小非负整数。输入可以为空，也可以包含重复值。请独立实现函数，并说明时间与空间复杂度。",
		Constraints: []string{"0 ≤ nums.length ≤ 100000", "0 ≤ nums[i] ≤ 1000000", "允许修改输入；请在解释中说明"},
		Topics:      []string{"数组", "原地标记"}, Difficulty: "BASIC", FunctionName: "missingInteger",
		SampleTestSet: "missing-integer-sample-v1", FormalTestSet: "missing-integer-formal-v1", ComparatorVersion: ComparatorIntegerExact,
		Limits:             judge.Limits{CPUTimeMS: 2000, WallTimeMS: 5000, MemoryKiB: 262144, Processes: 16, FilesBytes: 1048576, OutputBytes: 4096},
		Examples:           []Example{{Input: []int{0, 2, 2, 4}, Output: 1}, {Input: []int{1, 2, 3}, Output: 0}, {Input: []int{}, Output: 0}},
		SampleTests:        []judge.Test{{Input: []int{0, 2, 2, 4}, Expected: 1}, {Input: []int{1, 2, 3}, Expected: 0}, {Input: []int{}, Expected: 0}},
		FormalTests:        []judge.Test{{Input: []int{0}, Expected: 1}, {Input: []int{0, 0, 0}, Expected: 1}, {Input: []int{4, 3, 2, 1, 0}, Expected: 5}, {Input: []int{1000000, 0, 1, 2, 4}, Expected: 3}, {Input: []int{9, 7, 5, 3, 1}, Expected: 0}},
		GoTemplate:         "func missingInteger(nums []int) int {\n    // 在此独立实现\n    return 0\n}",
		JavaScriptTemplate: "function missingInteger(nums) {\n  // 在此独立实现\n  return 0;\n}",
		GoDriver:           "package main\nimport (\"encoding/json\";\"os\")\n" + candidateMarker + "\nfunc main(){ var nums []int; if json.NewDecoder(os.Stdin).Decode(&nums)!=nil { os.Exit(2) }; json.NewEncoder(os.Stdout).Encode(missingInteger(nums)) }\n",
		JavaScriptDriver:   "'use strict';\n" + candidateMarker + "\nconst nums=JSON.parse(require('node:fs').readFileSync(0,'utf8')); const result=missingInteger(nums); if(!Number.isSafeInteger(result)) throw new Error('integer result required'); process.stdout.write(JSON.stringify(result));\n",
	},
	"original-longest-consecutive": {
		ID: "original-longest-consecutive", Version: "longest-consecutive-v1", Title: "最长连续整数序列",
		Statement:   "给定一个整数数组，返回其中最长连续整数序列的长度。序列中的整数数值连续即可，数组中元素的先后顺序不限；重复值只计一次。要求平均时间复杂度为 O(n)，并说明时间与空间复杂度。",
		Constraints: []string{"0 ≤ nums.length ≤ 100000", "-1000000000 ≤ nums[i] ≤ 1000000000"},
		Topics:      []string{"数组", "哈希表"}, Difficulty: "STANDARD", FunctionName: "longestConsecutive",
		SampleTestSet: "longest-consecutive-sample-v1", FormalTestSet: "longest-consecutive-formal-v1", ComparatorVersion: ComparatorIntegerExact,
		Limits:             judge.Limits{CPUTimeMS: 2000, WallTimeMS: 5000, MemoryKiB: 262144, Processes: 16, FilesBytes: 1048576, OutputBytes: 4096},
		Examples:           []Example{{Input: []int{100, 4, 200, 1, 3, 2}, Output: 4}, {Input: []int{1, 2, 0, 1}, Output: 3}, {Input: []int{}, Output: 0}},
		SampleTests:        []judge.Test{{Input: []int{100, 4, 200, 1, 3, 2}, Expected: 4}, {Input: []int{1, 2, 0, 1}, Expected: 3}, {Input: []int{}, Expected: 0}},
		FormalTests:        []judge.Test{{Input: []int{-1, 0, 1}, Expected: 3}, {Input: []int{9, 1, 4, 7, 3, -1, 0, 5, 8, -1, 6}, Expected: 7}, {Input: []int{5, 5, 5, 5}, Expected: 1}, {Input: []int{1000000000, -1000000000}, Expected: 1}, {Input: []int{0, 2, 4, 6}, Expected: 1}},
		GoTemplate:         "func longestConsecutive(nums []int) int {\n    // 在此独立实现\n    return 0\n}",
		JavaScriptTemplate: "function longestConsecutive(nums) {\n  // 在此独立实现\n  return 0;\n}",
		GoDriver:           "package main\nimport (\"encoding/json\";\"os\")\n" + candidateMarker + "\nfunc main(){ var nums []int; if json.NewDecoder(os.Stdin).Decode(&nums)!=nil { os.Exit(2) }; json.NewEncoder(os.Stdout).Encode(longestConsecutive(nums)) }\n",
		JavaScriptDriver:   "'use strict';\n" + candidateMarker + "\nconst nums=JSON.parse(require('node:fs').readFileSync(0,'utf8')); const result=longestConsecutive(nums); if(!Number.isSafeInteger(result)) throw new Error('integer result required'); process.stdout.write(JSON.stringify(result));\n",
	},
	"original-maximum-subarray": {
		ID: "original-maximum-subarray", Version: "maximum-subarray-v1", Title: "最大连续子数组和",
		Statement:   "给定一个整数数组，返回和最大的非空连续子数组的元素和。空数组按 0 处理。请独立实现线性时间算法，并说明时间与空间复杂度。",
		Constraints: []string{"0 ≤ nums.length ≤ 100000", "-10000 ≤ nums[i] ≤ 10000"},
		Topics:      []string{"数组", "动态规划"}, Difficulty: "ADVANCED", FunctionName: "maxSubarraySum",
		SampleTestSet: "maximum-subarray-sample-v1", FormalTestSet: "maximum-subarray-formal-v1", ComparatorVersion: ComparatorIntegerExact,
		Limits:             judge.Limits{CPUTimeMS: 2000, WallTimeMS: 5000, MemoryKiB: 262144, Processes: 16, FilesBytes: 1048576, OutputBytes: 4096},
		Examples:           []Example{{Input: []int{-2, 1, -3, 4, -1, 2, 1, -5, 4}, Output: 6}, {Input: []int{-2, -1}, Output: -1}, {Input: []int{}, Output: 0}},
		SampleTests:        []judge.Test{{Input: []int{-2, 1, -3, 4, -1, 2, 1, -5, 4}, Expected: 6}, {Input: []int{-2, -1}, Expected: -1}, {Input: []int{}, Expected: 0}},
		FormalTests:        []judge.Test{{Input: []int{5}, Expected: 5}, {Input: []int{1, 2, 3, 4}, Expected: 10}, {Input: []int{-8, -3, -6, -2, -5, -4}, Expected: -2}, {Input: []int{-1, 0, -2}, Expected: 0}, {Input: []int{10000, -10000, 10000}, Expected: 10000}},
		GoTemplate:         "func maxSubarraySum(nums []int) int {\n    // 在此独立实现\n    return 0\n}",
		JavaScriptTemplate: "function maxSubarraySum(nums) {\n  // 在此独立实现\n  return 0;\n}",
		GoDriver:           "package main\nimport (\"encoding/json\";\"os\")\n" + candidateMarker + "\nfunc main(){ var nums []int; if json.NewDecoder(os.Stdin).Decode(&nums)!=nil { os.Exit(2) }; json.NewEncoder(os.Stdout).Encode(maxSubarraySum(nums)) }\n",
		JavaScriptDriver:   "'use strict';\n" + candidateMarker + "\nconst nums=JSON.parse(require('node:fs').readFileSync(0,'utf8')); const result=maxSubarraySum(nums); if(!Number.isSafeInteger(result)) throw new Error('integer result required'); process.stdout.write(JSON.stringify(result));\n",
	},
}

func Lookup(id string) (Definition, bool) {
	definition, ok := definitions[id]
	if !ok {
		return Definition{}, false
	}
	return clone(definition), true
}

func LookupProtocol(id, version string) (Definition, bool) {
	definition, ok := Lookup(id)
	return definition, ok && definition.Version == version
}

func All() []Definition {
	ids := make([]string, 0, len(definitions))
	for id := range definitions {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	items := make([]Definition, 0, len(ids))
	for _, id := range ids {
		items = append(items, clone(definitions[id]))
	}
	return items
}

func (d Definition) Tests(kind string) ([]judge.Test, string, bool) {
	var tests []judge.Test
	var version string
	switch kind {
	case "SAMPLE":
		tests, version = d.SampleTests, d.SampleTestSet
	case "FORMAL":
		tests, version = append(append([]judge.Test{}, d.SampleTests...), d.FormalTests...), d.FormalTestSet
	default:
		return nil, "", false
	}
	return cloneTests(tests), version, len(tests) > 0 && version != ""
}

func (d Definition) Driver(language string) (string, bool) {
	switch strings.ToUpper(language) {
	case "GO":
		return d.GoDriver, d.GoDriver != ""
	case "JAVASCRIPT":
		return d.JavaScriptDriver, d.JavaScriptDriver != ""
	default:
		return "", false
	}
}

func (d Definition) Template(language string) (string, bool) {
	switch strings.ToUpper(language) {
	case "GO":
		return d.GoTemplate, d.GoTemplate != ""
	case "JAVASCRIPT":
		return d.JavaScriptTemplate, d.JavaScriptTemplate != ""
	default:
		return "", false
	}
}

func clone(d Definition) Definition {
	d.Constraints = append([]string{}, d.Constraints...)
	d.Topics = append([]string{}, d.Topics...)
	d.Examples = append([]Example{}, d.Examples...)
	for i := range d.Examples {
		d.Examples[i].Input = append([]int{}, d.Examples[i].Input...)
	}
	d.SampleTests = cloneTests(d.SampleTests)
	d.FormalTests = cloneTests(d.FormalTests)
	return d
}

func cloneTests(tests []judge.Test) []judge.Test {
	out := make([]judge.Test, len(tests))
	for i, test := range tests {
		out[i] = judge.Test{Input: append([]int{}, test.Input...), Expected: test.Expected}
	}
	return out
}
