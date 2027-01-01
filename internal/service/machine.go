package service

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"
)

// DirectoryRoom 是学校/机房目录项。
type DirectoryRoom struct {
	RoomID   string `json:"room_id"`
	School   string `json:"school"`
	RoomName string `json:"room_name"`
}

// ReportDirectory 是数据中心的学校/机房目录。
type ReportDirectory struct {
	Schools []string        `json:"schools"`
	Rooms   []DirectoryRoom `json:"rooms"`
}

// PullReportDirectory 从数据中心拉取已登记的学校与机房信息（公开只读接口）。
func (s *Service) PullReportDirectory() (ReportDirectory, error) {
	cfg := s.GetReportConfig()
	reportURL := strings.TrimSpace(cfg.URL)
	if reportURL == "" {
		reportURL = DefaultReportURL
	}
	base, err := centerBaseURL(reportURL)
	if err != nil {
		return ReportDirectory{}, err
	}
	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Get(base + "/api/directory")
	if err != nil {
		return ReportDirectory{}, fmt.Errorf("无法连接数据中心：%v", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode == http.StatusNotFound {
		return ReportDirectory{}, errors.New("数据中心不支持拉取学校机房信息，请升级数据中心程序")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return ReportDirectory{}, fmt.Errorf("数据中心返回 %d：%s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var wrap struct {
		Code    int             `json:"code"`
		Message string          `json:"message"`
		Data    ReportDirectory `json:"data"`
	}
	if err := json.Unmarshal(body, &wrap); err != nil {
		return ReportDirectory{}, errors.New("数据中心不支持拉取学校机房信息，请升级数据中心程序")
	}
	if wrap.Code != 0 {
		msg := wrap.Message
		if msg == "" {
			msg = "未知错误"
		}
		return ReportDirectory{}, errors.New("拉取数据中心学校机房信息失败：" + msg)
	}
	out := ReportDirectory{Schools: []string{}, Rooms: []DirectoryRoom{}}
	seenSchool := map[string]bool{}
	seenRoom := map[string]bool{}
	for _, r := range wrap.Data.Rooms {
		school := strings.TrimSpace(r.School)
		roomName := strings.TrimSpace(r.RoomName)
		if school == "" || roomName == "" {
			continue
		}
		key := school + "\x00" + roomName
		if seenRoom[key] {
			continue
		}
		seenRoom[key] = true
		out.Rooms = append(out.Rooms, DirectoryRoom{RoomID: strings.TrimSpace(r.RoomID), School: school, RoomName: roomName})
		if !seenSchool[school] {
			seenSchool[school] = true
			out.Schools = append(out.Schools, school)
		}
	}
	// 兼容只返回 schools 列表的数据中心
	if len(out.Rooms) == 0 {
		for _, sc := range wrap.Data.Schools {
			sc = strings.TrimSpace(sc)
			if sc != "" && !seenSchool[sc] {
				seenSchool[sc] = true
				out.Schools = append(out.Schools, sc)
			}
		}
	}
	sort.Strings(out.Schools)
	sort.Slice(out.Rooms, func(i, j int) bool {
		if out.Rooms[i].School != out.Rooms[j].School {
			return out.Rooms[i].School < out.Rooms[j].School
		}
		return out.Rooms[i].RoomName < out.Rooms[j].RoomName
	})
	return out, nil
}

// LocalMachineOptions 是本机可选的学校与机房（来自本机机房字典与学生名单），以及当前设置。
// 机房所属学校优先取“本机设置”中的学校（若该机房就是本机房），否则按该机房学生最多的学校推断。
type LocalMachineOptions struct {
	Schools  []string        `json:"schools"`
	Rooms    []DirectoryRoom `json:"rooms"`
	School   string          `json:"school"`
	RoomID   string          `json:"room_id"`
	RoomName string          `json:"room_name"`
}

func (s *Service) LocalMachineOptions() LocalMachineOptions {
	gs := s.GetGeneralSettings()
	out := LocalMachineOptions{
		Schools: []string{},
		Rooms:   []DirectoryRoom{},
		School:  strings.TrimSpace(gs.School),
		RoomID:  strings.TrimSpace(gs.RoomID),
	}
	if out.RoomID != "" {
		_ = s.db.QueryRow(`SELECT name FROM rooms WHERE id=?`, out.RoomID).Scan(&out.RoomName)
	}
	seenSchool := map[string]bool{}
	addSchool := func(v string) {
		v = strings.TrimSpace(v)
		if v == "" || seenSchool[v] {
			return
		}
		seenSchool[v] = true
		out.Schools = append(out.Schools, v)
	}
	addSchool(out.School)

	// 已设置本机学校时，本机可选项只保留本校；仅首次配置（未设置学校）时才列出本机已有学校供选择。
	if out.School == "" {
		if rows, err := s.db.Query(`SELECT DISTINCT school FROM students WHERE school<>'' AND deleted_at='' ORDER BY school`); err == nil {
			for rows.Next() {
				var sch string
				if rows.Scan(&sch) == nil {
					addSchool(sch)
				}
			}
			rows.Close()
		}
	}

	roomsSQL := `SELECT r.id, r.name, COALESCE(NULLIF(r.school,''), (
			SELECT st.school FROM students st
			WHERE st.room_id = r.id AND st.school <> '' AND st.deleted_at=''
			GROUP BY st.school ORDER BY COUNT(*) DESC, st.school LIMIT 1
		), '')
		FROM rooms r`
	var roomArgs []any
	if out.School != "" {
		roomsSQL += ` WHERE r.school = ? OR r.school = ''`
		roomArgs = append(roomArgs, out.School)
	}
	roomsSQL += ` ORDER BY r.sort_order, r.name`
	rows, err := s.db.Query(roomsSQL, roomArgs...)
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var id, name, school string
			if err := rows.Scan(&id, &name, &school); err != nil {
				continue
			}
			name = strings.TrimSpace(name)
			school = strings.TrimSpace(school)
			if out.School != "" {
				school = out.School
			} else if id == out.RoomID && out.School != "" {
				school = out.School
			}
			out.Rooms = append(out.Rooms, DirectoryRoom{School: school, RoomName: name})
			addSchool(school)
		}
	}
	sort.Strings(out.Schools)
	return out
}
