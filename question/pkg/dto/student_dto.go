package dto

// StudentsDTO represents students
// swagger:model Students
type StudentsIDsDTO struct {
	// list of students id
	// required: true
	Students []string `json:"student_ids"`
}
