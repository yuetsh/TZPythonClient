package service

import (
	"fmt"
	"net"
	"path/filepath"
	"strings"
)

type ServerInfo struct {
	AppName            string              `json:"app_name"`
	Version            string              `json:"version"`
	Port               int                 `json:"port"`
	DataDir            string              `json:"data_dir"`
	UploadsDir         string              `json:"uploads_dir"`
	IPs                []string            `json:"ips"`
	StudentURLs        []string            `json:"student_urls"`
	PythonPath         string              `json:"python_path"`
	PythonOK           bool                `json:"python_ok"`
	PythonInitializing bool                `json:"python_initializing"`
	PythonError        string              `json:"python_error"`
	PythonRuntime      PythonRuntimeStatus `json:"python_runtime"`
	School             string              `json:"school"`
	RoomID             string              `json:"room_id"`
	RoomName           string              `json:"room_name"`
	CurrentExam        *Exam               `json:"current_exam"`
	CurrentSession     *Session            `json:"current_session"`
	StudentCount       int                 `json:"student_count"`
	ClassCount         int                 `json:"class_count"`
	RoomCount          int                 `json:"room_count"`
	ExamCount          int                 `json:"exam_count"`
	SubmissionCount    int                 `json:"submission_count"`
	PendingGrade       int                 `json:"pending_grade"`
}

func localIPs() []string {
	var ips []string
	ifaces, err := net.Interfaces()
	if err != nil {
		return ips
	}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			var ip net.IP
			switch v := a.(type) {
			case *net.IPNet:
				ip = v.IP
			case *net.IPAddr:
				ip = v.IP
			}
			if ip == nil || ip.IsLoopback() {
				continue
			}
			if v4 := ip.To4(); v4 != nil {
				ips = append(ips, v4.String())
			}
		}
	}
	// 常见内网段优先
	sortIPs := func(ip string) int {
		switch {
		case strings.HasPrefix(ip, "192.168."):
			return 0
		case strings.HasPrefix(ip, "10."):
			return 1
		case strings.HasPrefix(ip, "172."):
			return 2
		default:
			return 3
		}
	}
	for i := 1; i < len(ips); i++ {
		for j := i; j > 0 && sortIPs(ips[j]) < sortIPs(ips[j-1]); j-- {
			ips[j], ips[j-1] = ips[j-1], ips[j]
		}
	}
	if len(ips) == 0 {
		ips = append(ips, "127.0.0.1")
	}
	return ips
}

func (s *Service) Info(appName string) ServerInfo {
	gs := s.GetGeneralSettings()
	info := ServerInfo{
		AppName:    appName,
		Version:    s.version,
		Port:       s.port,
		DataDir:    s.dataDir,
		UploadsDir: filepath.Join(s.dataDir, "uploads"),
		IPs:        localIPs(),
		School:     gs.School,
		RoomID:     gs.RoomID,
	}
	for _, ip := range info.IPs {
		info.StudentURLs = append(info.StudentURLs, fmt.Sprintf("http://%s:%d", ip, s.port))
	}
	py, perr := s.PythonPath()
	info.PythonPath = py
	if perr != nil {
		info.PythonError = perr.Error()
	} else if py == "" {
		info.PythonInitializing = true
	} else {
		info.PythonOK = true
	}
	info.PythonRuntime = s.python.status()
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM students WHERE deleted_at=''`).Scan(&info.StudentCount)
	if gs.School != "" {
		_ = s.db.QueryRow(`SELECT COUNT(*) FROM classes WHERE school=?`, gs.School).Scan(&info.ClassCount)
		_ = s.db.QueryRow(`SELECT COUNT(*) FROM rooms WHERE school=?`, gs.School).Scan(&info.RoomCount)
	} else {
		_ = s.db.QueryRow(`SELECT COUNT(*) FROM classes`).Scan(&info.ClassCount)
		_ = s.db.QueryRow(`SELECT COUNT(*) FROM rooms`).Scan(&info.RoomCount)
	}
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM exams`).Scan(&info.ExamCount)
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM submissions WHERE status='submitted'`).Scan(&info.SubmissionCount)
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM submission_scores WHERE status IN ('pending_run','judge_error','waiting_answers')`).Scan(&info.PendingGrade)
	info.CurrentSession = s.CurrentSession()
	info.CurrentExam = s.CurrentExam()
	if gs.RoomID != "" {
		_ = s.db.QueryRow(`SELECT name FROM rooms WHERE id=?`, gs.RoomID).Scan(&info.RoomName)
	}
	return info
}
