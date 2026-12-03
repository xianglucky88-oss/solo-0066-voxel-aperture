// Command detectorcompare runs the detector comparison solver from a JSON
// request file. It uses the same lenient decoder and core solver as the HTTP
// workbench. Example:
//
//	detectorcompare -request request.json -output result.json
//	detectorcompare -request request.json | jq .forecast
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"

	"example.com/voxel-aperture/internal/workbench"
)

func main() {
	requestPath := flag.String("request", "", "detector request JSON path (use - for stdin)")
	outputPath := flag.String("output", "", "result JSON path (default: stdout)")
	flag.Parse()

	if *requestPath == "" {
		fmt.Fprintln(os.Stderr, "usage: detectorcompare -request <request.json> [-output <result.json>]")
		os.Exit(2)
	}

	var data []byte
	var err error
	if *requestPath == "-" {
		data, err = os.ReadFile("/dev/stdin")
	} else {
		data, err = os.ReadFile(*requestPath)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "读取请求失败：%v\n", err)
		os.Exit(2)
	}

	req, err := workbench.DecodeDetectorRequestJSON(data)
	if err != nil {
		fmt.Fprintf(os.Stderr, "无效请求：%v\n", err)
		os.Exit(2)
	}
	result, err := workbench.SolveDetectorRequest(*req)
	if err != nil {
		fmt.Fprintf(os.Stderr, "对照失败：%v\n", err)
		os.Exit(1)
	}

	var out *os.File
	if *outputPath == "" {
		out = os.Stdout
	} else {
		out, err = os.Create(*outputPath)
		if err != nil {
			fmt.Fprintf(os.Stderr, "创建输出失败：%v\n", err)
			os.Exit(2)
		}
		defer out.Close()
	}
	encoder := json.NewEncoder(out)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(result); err != nil {
		fmt.Fprintf(os.Stderr, "写出结果失败：%v\n", err)
		os.Exit(1)
	}
}
