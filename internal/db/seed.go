package db

import (
	"fmt"
	"math/rand"
	"time"
)

// SeedSampleData inserts `count` synthetic monk/patient stay records for testing.
func (s *Store) SeedSampleData(count int) error {
	if count <= 0 {
		return nil
	}

	r := rand.New(rand.NewSource(time.Now().UnixNano()))
	now := time.Now()

	monkFirstNames := []string{
		"สมชาย", "วิชัย", "สุรชัย", "ประเสริฐ", "บุญมี", "ทองดี", "คำมี", "สมบัติ",
		"ประสิทธิ์", "จำลอง", "สำราญ", "อุดม", "พูลผล", "สวัสดิ์", "ไพศาล", "ถาวร",
		"บุญส่ง", "มานะ", "วีระ", "สุพจน์", "กิตติ", "ธนพล", "อนุชา", "พงษ์ศักดิ์",
	}
	lastNames := []string{
		"ศรีสุข", "จันทรา", "โพธิ์ทอง", "แก้วมณี", "สุวรรณ", "บุญเกิด", "วงศ์สว่าง", "ชัยมงคล",
		"อินทร์แก้ว", "แสงจันทร์", "มงคล", "เจริญสุข", "ธรรมรักษ์", "พรหมมา", "ราชสีห์", "ศรีวิไล",
	}
	prefixes := []string{"พระ", "พระ", "พระ", "พระครู", "พระมหา", "สามเณร", "นาย"}

	places := []struct {
		temple   string
		tambon   string
		amphoe   string
		province string
		zip      string
	}{
		{"วัดป่าแสงอรุณ", "พระลับ", "เมืองขอนแก่น", "ขอนแก่น", "40000"},
		{"วัดหนองแวงพระอารามหลวง", "ในเมือง", "เมืองขอนแก่น", "ขอนแก่น", "40000"},
		{"วัดทุ่งเศรษฐี", "พระลับ", "เมืองขอนแก่น", "ขอนแก่น", "40000"},
		{"วัดป่าบ้านตาด", "บ้านตาด", "เมืองอุดรธานี", "อุดรธานี", "41000"},
		{"วัดศรีนวล", "ในเมือง", "เมืองขอนแก่น", "ขอนแก่น", "40000"},
		{"วัดป่าโนนนิเวศน์", "หมากแข้ง", "เมืองอุดรธานี", "อุดรธานี", "41000"},
		{"วัดกลาง", "ตลาด", "เมืองมหาสารคาม", "มหาสารคาม", "44000"},
		{"วัดบูรพา", "ในเมือง", "เมืองร้อยเอ็ด", "ร้อยเอ็ด", "45000"},
		{"วัดชัยศรี", "สาวะถี", "เมืองขอนแก่น", "ขอนแก่น", "40000"},
		{"วัดป่าวิเวกธรรม", "ในเมือง", "เมืองขอนแก่น", "ขอนแก่น", "40000"},
		{"วัดท่าประชุม", "หนองเรือ", "หนองเรือ", "ขอนแก่น", "40210"},
		{"วัดสระทอง", "ชุมแพ", "ชุมแพ", "ขอนแก่น", "40130"},
	}

	patientTypes := []string{
		"พระภิกษุ (OPD รอนัด)",
		"พระภิกษุ (รอทำหัตถการ/ผ่าตัด)",
		"พระภิกษุ (พักฟื้น/ส่งต่อ)",
		"สามเณร",
		"ผู้ติดตาม / ฆราวาส",
	}
	reasons := []string{
		"รอตรวจตามนัด",
		"รอผล Lab / X-ray / MRI",
		"รอผ่าตัด / ส่องกล้อง / หัตถการ",
		"รอรับยา / ให้ยา",
		"รอรถ / เดินทางกลับวัด",
		"อื่น ๆ",
	}
	details := []string{
		"นัดคลินิกอายุรกรรม 09.00 น.",
		"รอผล CT Scan ช่วงบ่าย",
		"นัดคลินิกจักษุ 08.30 น.",
		"รอญาติโยมมารับกลับวัด",
		"พักฟื้นหลังทำหัตถการ",
		"",
	}

	for i := 1; i <= count; i++ {
		hn := fmt.Sprintf("SM%04d", i)
		prefix := prefixes[r.Intn(len(prefixes))]
		if prefix == "สามเณร" && r.Intn(2) == 0 {
			prefix = "พระ"
		}
		fullName := fmt.Sprintf("%s %s", monkFirstNames[r.Intn(len(monkFirstNames))], lastNames[r.Intn(len(lastNames))])
		ageYears := 22 + r.Intn(60)
		birthDate := now.AddDate(-ageYears, -r.Intn(12), -r.Intn(28)).Format("2006-01-02")
		pl := places[r.Intn(len(places))]
		phone := fmt.Sprintf("08%d-%03d-%04d", 1+r.Intn(8), r.Intn(1000), r.Intn(10000))
		idCard := fmt.Sprintf("14099%08d", 10000000+i*137)

		p := Patient{
			HN:          hn,
			TitlePrefix: prefix,
			FullName:    fullName,
			BirthDate:   birthDate,
			Gender:      "MALE",
			IDCard:      idCard,
			TempleName:  pl.temple,
			Tambon:      pl.tambon,
			Amphoe:      pl.amphoe,
			Province:    pl.province,
			Zipcode:     pl.zip,
			Phone:       phone,
		}

		// Spread stays across the past 365 days; keep ~35 active, ~5 overdue, rest checked out/cancelled.
		var daysAgo int
		var status string
		var checkin, plannedOut, actualOut string

		switch {
		case i <= 30:
			daysAgo = r.Intn(5)
			checkin = now.AddDate(0, 0, -daysAgo).Format("2006-01-02")
			plannedOut = now.AddDate(0, 0, r.Intn(4)).Format("2006-01-02")
			status = "ACTIVE"
		case i <= 36:
			daysAgo = 6 + r.Intn(6)
			checkin = now.AddDate(0, 0, -daysAgo).Format("2006-01-02")
			plannedOut = now.AddDate(0, 0, -(1 + r.Intn(3))).Format("2006-01-02")
			status = "ACTIVE" // Overdue
		case i <= 240:
			daysAgo = 1 + r.Intn(350)
			stayLen := 1 + r.Intn(6)
			checkinTime := now.AddDate(0, 0, -daysAgo)
			checkin = checkinTime.Format("2006-01-02")
			plannedOut = checkinTime.AddDate(0, 0, stayLen).Format("2006-01-02")
			actualOut = plannedOut
			status = "CHECKED_OUT"
		default:
			daysAgo = 5 + r.Intn(180)
			checkin = now.AddDate(0, 0, -daysAgo).Format("2006-01-02")
			plannedOut = checkin
			status = "CANCELLED"
		}

		ptType := patientTypes[r.Intn(len(patientTypes))]
		if prefix == "สามเณร" {
			ptType = "สามเณร"
		} else if prefix == "นาย" {
			ptType = "ผู้ติดตาม / ฆราวาส"
		}

		bedNo := fmt.Sprintf("เตียง %d", 1+r.Intn(24))
		st := Stay{
			HN:                  hn,
			CheckinDate:         checkin,
			PlannedCheckoutDate: plannedOut,
			ActualCheckoutDate:  actualOut,
			PatientType:         ptType,
			StayReason:          reasons[r.Intn(len(reasons))],
			StayDetail:          details[r.Intn(len(details))],
			BedNo:               bedNo,
			Status:              "ACTIVE",
			CreatedBy:           "system",
		}

		id, err := s.CreateStay(p, st)
		if err != nil {
			return fmt.Errorf("seed %s: %w", hn, err)
		}
		if status == "CHECKED_OUT" {
			if err := s.CheckoutStay(id, actualOut, "system"); err != nil {
				return err
			}
		} else if status == "CANCELLED" {
			if err := s.CancelStay(id, "system"); err != nil {
				return err
			}
		}
	}
	return nil
}
