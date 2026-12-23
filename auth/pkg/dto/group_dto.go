package dto

type StudentDTO struct {
	ID       string `json:"id"`
	Username string `json:"username"`
	Fullname string `json:"fullname"`
}

type GroupDTO struct {
	ID       string       `json:"id"`
	Name     string       `json:"name"`
	MentorID string       `json:"mentor_id,omitempty"`
	Students []StudentDTO `json:"students"`
}
