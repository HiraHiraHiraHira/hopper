package comfy

import "testing"

func TestParseHistoryOutputFiles_MixedTypesVideoAndAudio(t *testing.T) {
	// Real ComfyUI SaveVideo / VHS_VideoCombine history includes "animated": [true]
	// which previously caused strong-typed json.Unmarshal to fail silently.
	videoJSON := []byte(`{
		"pid-video-1": {
			"status": {"status_str": "success", "messages": []},
			"outputs": {
				"14": {
					"images": [
						{"filename": "hopper_minimax_h3_00001.mp4", "subfolder": "video", "type": "output"}
					],
					"animated": [true]
				},
				"99": {
					"text": ["debug note"]
				}
			}
		}
	}`)

	found, files, err := parseHistoryOutputFiles(videoJSON, "pid-video-1", "video")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !found {
		t.Fatalf("expected prompt entry to be found")
	}
	if len(files) != 1 || files[0].Filename != "hopper_minimax_h3_00001.mp4" || files[0].Subfolder != "video" {
		t.Fatalf("unexpected video files: %+v", files)
	}

	audioJSON := []byte(`{
		"pid-audio-1": {
			"status": {"status_str": "success", "messages": []},
			"outputs": {
				"42": {
					"audio": [
						{"filename": "ace_step_00001.flac", "subfolder": "audio", "type": "output"}
					],
					"animated": [false]
				}
			}
		}
	}`)
	found, files, err = parseHistoryOutputFiles(audioJSON, "pid-audio-1", "audio")
	if err != nil || !found || len(files) != 1 || files[0].Filename != "ace_step_00001.flac" {
		t.Fatalf("unexpected audio parse result: found=%v files=%+v err=%v", found, files, err)
	}

	errJSON := []byte(`{
		"pid-err-1": {
			"status": {"status_str": "error", "messages": [["execution_error", {"exception_message": "OOM"}]]},
			"outputs": {}
		}
	}`)
	found, _, err = parseHistoryOutputFiles(errJSON, "pid-err-1", "image")
	if !found || err == nil {
		t.Fatalf("expected error status to surface execution error, got found=%v err=%v", found, err)
	}
}

func TestParseObjectInfo_ClassicAndV3Combo(t *testing.T) {
	raw := []byte(`{
		"CheckpointLoaderSimple": {
			"input": {
				"required": {
					"ckpt_name": [["NoobAI-XL-v1.1.safetensors", "nai4lite.safetensors"]]
				}
			}
		},
		"UNETLoader": {
			"input": {
				"required": {
					"unet_name": ["COMBO", {"options": ["z_image_turbo_int8.safetensors", "krea2.safetensors"]}],
					"weight_dtype": [["default", "fp8_e4m3fn"]]
				}
			}
		}
	}`)
	oi, err := parseObjectInfo(raw)
	if err != nil {
		t.Fatalf("parseObjectInfo error: %v", err)
	}
	if !oi.Online || !oi.HasNode("CheckpointLoaderSimple") || oi.HasNode("MissingNode") {
		t.Fatalf("unexpected HasNode state: %+v", oi)
	}
	ckpts := oi.InputOptions("CheckpointLoaderSimple", "ckpt_name")
	if len(ckpts) != 2 || ckpts[1] != "nai4lite.safetensors" {
		t.Fatalf("unexpected ckpt options: %+v", ckpts)
	}
	unets := oi.InputOptions("UNETLoader", "unet_name")
	if len(unets) != 2 || unets[0] != "z_image_turbo_int8.safetensors" {
		t.Fatalf("unexpected v3 combo unet options: %+v", unets)
	}
}
