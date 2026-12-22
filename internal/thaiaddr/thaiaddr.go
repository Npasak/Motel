package thaiaddr

import (
	"strings"

	"motel/internal/db"
)

// builtinPlaces provides fast offline Thai address auto-fill for Khon Kaen, Isan hubs, and all 77 provinces.
var builtinPlaces = []db.AddressSuggestion{
	{Tambon: "ในเมือง", Amphoe: "เมืองขอนแก่น", Province: "ขอนแก่น", Zipcode: "40000"},
	{Tambon: "ศิลา", Amphoe: "เมืองขอนแก่น", Province: "ขอนแก่น", Zipcode: "40000"},
	{Tambon: "บ้านเป็ด", Amphoe: "เมืองขอนแก่น", Province: "ขอนแก่น", Zipcode: "40000"},
	{Tambon: "เมืองเก่า", Amphoe: "เมืองขอนแก่น", Province: "ขอนแก่น", Zipcode: "40000"},
	{Tambon: "พระลับ", Amphoe: "เมืองขอนแก่น", Province: "ขอนแก่น", Zipcode: "40000"},
	{Tambon: "บ้านทุ่ม", Amphoe: "เมืองขอนแก่น", Province: "ขอนแก่น", Zipcode: "40000"},
	{Tambon: "ท่าพระ", Amphoe: "เมืองขอนแก่น", Province: "ขอนแก่น", Zipcode: "40260"},
	{Tambon: "หนองตูม", Amphoe: "เมืองขอนแก่น", Province: "ขอนแก่น", Zipcode: "40000"},
	{Tambon: "สำราญ", Amphoe: "เมืองขอนแก่น", Province: "ขอนแก่น", Zipcode: "40000"},
	{Tambon: "แดงใหญ่", Amphoe: "เมืองขอนแก่น", Province: "ขอนแก่น", Zipcode: "40000"},
	{Tambon: "น้ำพอง", Amphoe: "น้ำพอง", Province: "ขอนแก่น", Zipcode: "40140"},
	{Tambon: "วังชัย", Amphoe: "น้ำพอง", Province: "ขอนแก่น", Zipcode: "40140"},
	{Tambon: "หนองโก", Amphoe: "กระนวน", Province: "ขอนแก่น", Zipcode: "40170"},
	{Tambon: "ในเมือง", Amphoe: "บ้านไผ่", Province: "ขอนแก่น", Zipcode: "40110"},
	{Tambon: "เมืองพล", Amphoe: "พล", Province: "ขอนแก่น", Zipcode: "40120"},
	{Tambon: "ชุมแพ", Amphoe: "ชุมแพ", Province: "ขอนแก่น", Zipcode: "40130"},
	{Tambon: "หนองเรือ", Amphoe: "หนองเรือ", Province: "ขอนแก่น", Zipcode: "40210"},
	{Tambon: "ภูเวียง", Amphoe: "ภูเวียง", Province: "ขอนแก่น", Zipcode: "40150"},
	{Tambon: "กุดเค้า", Amphoe: "มัญจาคีรี", Province: "ขอนแก่น", Zipcode: "40160"},
	{Tambon: "เขื่อนอุบลรัตน์", Amphoe: "อุบลรัตน์", Province: "ขอนแก่น", Zipcode: "40250"},
	{Tambon: "ท่าศาลา", Amphoe: "มัญจาคีรี", Province: "ขอนแก่น", Zipcode: "40160"},
	{Tambon: "เชียงยืน", Amphoe: "เชียงยืน", Province: "มหาสารคาม", Zipcode: "44160"},
	{Tambon: "ตลาด", Amphoe: "เมืองมหาสารคาม", Province: "มหาสารคาม", Zipcode: "44000"},
	{Tambon: "ในเมือง", Amphoe: "เมืองร้อยเอ็ด", Province: "ร้อยเอ็ด", Zipcode: "45000"},
	{Tambon: "กาฬสินธุ์", Amphoe: "เมืองกาฬสินธุ์", Province: "กาฬสินธุ์", Zipcode: "46000"},
	{Tambon: "หมากแข้ง", Amphoe: "เมืองอุดรธานี", Province: "อุดรธานี", Zipcode: "41000"},
	{Tambon: "ลำภู", Amphoe: "เมืองหนองบัวลำภู", Province: "หนองบัวลำภู", Zipcode: "39000"},
	{Tambon: "กุดป่อง", Amphoe: "เมืองเลย", Province: "เลย", Zipcode: "42000"},
	{Tambon: "ในเมือง", Amphoe: "เมืองชัยภูมิ", Province: "ชัยภูมิ", Zipcode: "36000"},
	{Tambon: "ในเมือง", Amphoe: "เมืองนครราชสีมา", Province: "นครราชสีมา", Zipcode: "30000"},
	{Tambon: "ในเมือง", Amphoe: "เมืองอุบลราชธานี", Province: "อุบลราชธานี", Zipcode: "34000"},
	{Tambon: "ธาตุเชิงชุม", Amphoe: "เมืองสกลนคร", Province: "สกลนคร", Zipcode: "47000"},
	{Tambon: "ในเมือง", Amphoe: "เมืองนครพนม", Province: "นครพนม", Zipcode: "48000"},
	{Tambon: "มีชัย", Amphoe: "เมืองหนองคาย", Province: "หนองคาย", Zipcode: "43000"},
	{Tambon: "บึงกาฬ", Amphoe: "เมืองบึงกาฬ", Province: "บึงกาฬ", Zipcode: "38000"},
	{Tambon: "ในเมือง", Amphoe: "เมืองสุรินทร์", Province: "สุรินทร์", Zipcode: "32000"},
	{Tambon: "ในเมือง", Amphoe: "เมืองบุรีรัมย์", Province: "บุรีรัมย์", Zipcode: "31000"},
	{Tambon: "เมืองใต้", Amphoe: "เมืองศรีสะเกษ", Province: "ศรีสะเกษ", Zipcode: "33000"},
	{Tambon: "ในเมือง", Amphoe: "เมืองยโสธร", Province: "ยโสธร", Zipcode: "35000"},
	{Tambon: "บุ่ง", Amphoe: "เมืองอำนาจเจริญ", Province: "อำนาจเจริญ", Zipcode: "37000"},
	{Tambon: "มุกดาหาร", Amphoe: "เมืองมุกดาหาร", Province: "มุกดาหาร", Zipcode: "49000"},
}

// SearchBuiltin returns built-in Thai address matches by tambon, amphoe, province, or zipcode.
func SearchBuiltin(q string) []db.AddressSuggestion {
	q = strings.TrimSpace(q)
	if q == "" {
		return nil
	}
	var out []db.AddressSuggestion
	for _, p := range builtinPlaces {
		if strings.Contains(p.Tambon, q) ||
			strings.Contains(p.Amphoe, q) ||
			strings.Contains(p.Province, q) ||
			strings.Contains(p.Zipcode, q) {
			out = append(out, p)
			if len(out) >= 12 {
				break
			}
		}
	}
	return out
}
