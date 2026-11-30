package zmfseries

// DefaultSlots is the canonical 15-slot, 60-second template from delivery §2.2.
// Every call returns fresh slices/maps so a caller cannot mutate later series.
func DefaultSlots() []SlotTemplate {
	return []SlotTemplate{
		{SlotNo: 1, Role: "开场钩子", CameraMove: "缓推", MotionElements: []string{"发丝", "衣袂", "眼神"}, Constraints: map[string]any{"subject_height_min": 0.30, "face_direction": "front_to_3q", "top_safe_area": 0.33, "contrast": "highest"}},
		{SlotNo: 2, Role: "世界观定场", CameraMove: "横移或缓拉", MotionElements: []string{"云", "海浪", "光斑"}, Constraints: map[string]any{}},
		{SlotNo: 3, Role: "主镜 A", CameraMove: "缓推", MotionElements: []string{"衣袂", "兵器", "粒子"}, Constraints: map[string]any{}},
		{SlotNo: 4, Role: "细节镜", CameraMove: "微推或静止", MotionElements: []string{"光泽", "烟尘"}, Constraints: map[string]any{}},
		{SlotNo: 5, Role: "主镜 B", CameraMove: "跟随", MotionElements: []string{"衣袂", "发丝"}, Constraints: map[string]any{}},
		{SlotNo: 6, Role: "过渡", CameraMove: "横移", MotionElements: []string{"云", "水", "花瓣"}, Constraints: map[string]any{}},
		{SlotNo: 7, Role: "主镜 C", CameraMove: "环绕或甩", MotionElements: []string{"全身"}, Constraints: map[string]any{}},
		{SlotNo: 8, Role: "节奏钩子", CameraMove: "急推", MotionElements: []string{"爆发元素（剑光/浪头）"}, Constraints: map[string]any{"impact": true}},
		{SlotNo: 9, Role: "主镜 D", CameraMove: "缓推", MotionElements: []string{"环境元素"}, Constraints: map[string]any{}},
		{SlotNo: 10, Role: "细节镜", CameraMove: "静止微动", MotionElements: []string{"光", "烟"}, Constraints: map[string]any{}},
		{SlotNo: 11, Role: "主镜 E", CameraMove: "缓拉", MotionElements: []string{"云海"}, Constraints: map[string]any{}},
		{SlotNo: 12, Role: "过渡", CameraMove: "横移", MotionElements: []string{"水", "光"}, Constraints: map[string]any{}},
		{SlotNo: 13, Role: "主镜 F", CameraMove: "缓推", MotionElements: []string{"衣袂", "光"}, Constraints: map[string]any{}},
		{SlotNo: 14, Role: "收尾镜", CameraMove: "缓拉", MotionElements: []string{"发丝", "云"}, Constraints: map[string]any{}},
		{SlotNo: 15, Role: "落版", CameraMove: "静止微动", MotionElements: []string{"光斑"}, Constraints: map[string]any{"subject_height_max": 0.25, "bottom_safe_area": 0.33, "mood": "calm"}},
	}
}
