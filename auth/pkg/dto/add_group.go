package dto

type AddGroupRequestDTO struct {
	// required: true
	Title string `json:"title"`
	// required: true
	MentorID string `json:"mentor_id"`
}

type AddGroupResponseDTO struct {
	GroupID string `json:"group_id"`
}
