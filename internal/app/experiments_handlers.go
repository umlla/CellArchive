package app

import (
	"net/http"
	"strings"
)

// 细胞实验 / 待办 / 课题讨论 三个模块的 HTTP 入口。

func (a *App) handleListExperiments(w http.ResponseWriter, r *http.Request) {
	withCheckpoints := 0
	if value, ok := parsePositiveInt(r.URL.Query().Get("with_checkpoints")); ok {
		withCheckpoints = int(value)
	}
	rows, err := listExperiments(r.Context(), a.store.DB(),
		r.URL.Query().Get("status"),
		r.URL.Query().Get("q"),
		r.URL.Query().Get("scope"),
		withCheckpoints,
		queryBool(r, "only_shelved", false),
	)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rows)
}

func (a *App) handleExperimentSummary(w http.ResponseWriter, r *http.Request) {
	payload, err := experimentSummary(r.Context(), a.store.DB())
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, payload)
}

func (a *App) handleExperimentMeta(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, experimentChoices())
}

func (a *App) handleExperimentWeek(w http.ResponseWriter, r *http.Request) {
	payload, err := weekView(r.Context(), a.store.DB(), r.URL.Query().Get("start"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, payload)
}

func (a *App) handleExperimentMonth(w http.ResponseWriter, r *http.Request) {
	payload, err := monthView(r.Context(), a.store.DB(), r.URL.Query().Get("month"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, payload)
}

func (a *App) handleGetExperiment(w http.ResponseWriter, r *http.Request) {
	experimentID, err := pathID(r)
	if err != nil {
		writeError(w, err)
		return
	}
	row, err := getExperiment(r.Context(), a.store.DB(), experimentID)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, row)
}

func (a *App) handleCreateExperiment(w http.ResponseWriter, r *http.Request) {
	a.runWrite(w, r, http.StatusCreated, func(tx *sqlTx) (any, error) {
		payload, err := readBody(r)
		if err != nil {
			return nil, err
		}
		return createExperiment(r.Context(), tx, payload, a.username(r))
	})
}

func (a *App) handleUpdateExperiment(w http.ResponseWriter, r *http.Request) {
	experimentID, err := pathID(r)
	if err != nil {
		writeError(w, err)
		return
	}
	a.runWrite(w, r, http.StatusOK, func(tx *sqlTx) (any, error) {
		payload, err := readBody(r)
		if err != nil {
			return nil, err
		}
		return updateExperiment(r.Context(), tx, experimentID, payload, a.username(r))
	})
}

func (a *App) handleDeleteExperiment(w http.ResponseWriter, r *http.Request) {
	experimentID, err := pathID(r)
	if err != nil {
		writeError(w, err)
		return
	}
	a.runWrite(w, r, http.StatusOK, func(tx *sqlTx) (any, error) {
		return deleteExperiment(r.Context(), tx, experimentID, a.username(r))
	})
}

func (a *App) handleFinishExperiment(w http.ResponseWriter, r *http.Request) {
	experimentID, err := pathID(r)
	if err != nil {
		writeError(w, err)
		return
	}
	a.runWrite(w, r, http.StatusOK, func(tx *sqlTx) (any, error) {
		payload, err := readBodyOptional(r)
		if err != nil {
			return nil, err
		}
		return finishExperiment(r.Context(), tx, experimentID, payload, a.username(r))
	})
}

func (a *App) handleShelveExperiment(w http.ResponseWriter, r *http.Request) {
	experimentID, err := pathID(r)
	if err != nil {
		writeError(w, err)
		return
	}
	a.runWrite(w, r, http.StatusOK, func(tx *sqlTx) (any, error) {
		return shelveExperiment(r.Context(), tx, experimentID, a.username(r))
	})
}

func (a *App) handleUnshelveExperiment(w http.ResponseWriter, r *http.Request) {
	experimentID, err := pathID(r)
	if err != nil {
		writeError(w, err)
		return
	}
	a.runWrite(w, r, http.StatusOK, func(tx *sqlTx) (any, error) {
		payload, err := readBodyOptional(r)
		if err != nil {
			return nil, err
		}
		return unshelveExperiment(r.Context(), tx, experimentID, payload, a.username(r))
	})
}

func (a *App) handleAddCheckpoint(w http.ResponseWriter, r *http.Request) {
	experimentID, err := pathID(r)
	if err != nil {
		writeError(w, err)
		return
	}
	a.runWrite(w, r, http.StatusCreated, func(tx *sqlTx) (any, error) {
		payload, err := readBody(r)
		if err != nil {
			return nil, err
		}
		return addCheckpoint(r.Context(), tx, experimentID, payload, a.username(r))
	})
}

func (a *App) handleCompleteCheckpoint(w http.ResponseWriter, r *http.Request) {
	experimentID, err := pathID(r)
	if err != nil {
		writeError(w, err)
		return
	}
	a.runWrite(w, r, http.StatusOK, func(tx *sqlTx) (any, error) {
		payload, err := readBodyOptional(r)
		if err != nil {
			return nil, err
		}
		return completeCheckpoint(r.Context(), tx, experimentID, payload, a.username(r))
	})
}

// checkpointIDs 从路径里取实验 id 与检查点 id
func checkpointIDs(r *http.Request) (int64, int64, error) {
	experimentID, err := pathID(r)
	if err != nil {
		return 0, 0, err
	}
	raw := strings.TrimSpace(r.PathValue("checkpoint_id"))
	checkpointID, ok := parsePositiveInt(raw)
	if !ok {
		return 0, 0, validationError("无效的检查点 id：" + raw)
	}
	return experimentID, checkpointID, nil
}

func (a *App) handleUpdateCheckpoint(w http.ResponseWriter, r *http.Request) {
	experimentID, checkpointID, err := checkpointIDs(r)
	if err != nil {
		writeError(w, err)
		return
	}
	a.runWrite(w, r, http.StatusOK, func(tx *sqlTx) (any, error) {
		payload, err := readBody(r)
		if err != nil {
			return nil, err
		}
		return updateCheckpoint(r.Context(), tx, experimentID, checkpointID, payload, a.username(r))
	})
}

func (a *App) handleReopenCheckpoint(w http.ResponseWriter, r *http.Request) {
	experimentID, checkpointID, err := checkpointIDs(r)
	if err != nil {
		writeError(w, err)
		return
	}
	a.runWrite(w, r, http.StatusOK, func(tx *sqlTx) (any, error) {
		return reopenCheckpoint(r.Context(), tx, experimentID, checkpointID, a.username(r))
	})
}

func (a *App) handlePostponeCheckpoint(w http.ResponseWriter, r *http.Request) {
	experimentID, checkpointID, err := checkpointIDs(r)
	if err != nil {
		writeError(w, err)
		return
	}
	a.runWrite(w, r, http.StatusOK, func(tx *sqlTx) (any, error) {
		payload, err := readBodyOptional(r)
		if err != nil {
			return nil, err
		}
		return postponeCheckpoint(r.Context(), tx, experimentID, checkpointID, payload, a.username(r))
	})
}

func (a *App) handleDeleteCheckpoint(w http.ResponseWriter, r *http.Request) {
	experimentID, checkpointID, err := checkpointIDs(r)
	if err != nil {
		writeError(w, err)
		return
	}
	a.runWrite(w, r, http.StatusOK, func(tx *sqlTx) (any, error) {
		return deleteCheckpoint(r.Context(), tx, experimentID, checkpointID, a.username(r))
	})
}

// ---------------- 待办 ----------------

func (a *App) handleListTodos(w http.ResponseWriter, r *http.Request) {
	rows, err := listTodos(r.Context(), a.store.DB(),
		r.URL.Query().Get("start"),
		r.URL.Query().Get("end"),
		queryBool(r, "include_done", true),
		queryBool(r, "only_done", false),
		queryBool(r, "only_shelved", false),
		r.URL.Query().Get("q"),
	)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rows)
}

func (a *App) handleTodoStats(w http.ResponseWriter, r *http.Request) {
	payload, err := todoStats(r.Context(), a.store.DB())
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, payload)
}

func (a *App) handleGetTodo(w http.ResponseWriter, r *http.Request) {
	todoID, err := pathID(r)
	if err != nil {
		writeError(w, err)
		return
	}
	row, err := getTodo(r.Context(), a.store.DB(), todoID)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, row)
}

func (a *App) handleCreateTodo(w http.ResponseWriter, r *http.Request) {
	a.runWrite(w, r, http.StatusCreated, func(tx *sqlTx) (any, error) {
		payload, err := readBody(r)
		if err != nil {
			return nil, err
		}
		return createTodo(r.Context(), tx, payload, a.username(r))
	})
}

func (a *App) handleCreateShelvedTodo(w http.ResponseWriter, r *http.Request) {
	a.runWrite(w, r, http.StatusCreated, func(tx *sqlTx) (any, error) {
		payload, err := readBody(r)
		if err != nil {
			return nil, err
		}
		return createShelvedTodo(r.Context(), tx, payload, a.username(r))
	})
}

func (a *App) handleUpdateTodo(w http.ResponseWriter, r *http.Request) {
	todoID, err := pathID(r)
	if err != nil {
		writeError(w, err)
		return
	}
	a.runWrite(w, r, http.StatusOK, func(tx *sqlTx) (any, error) {
		payload, err := readBody(r)
		if err != nil {
			return nil, err
		}
		return updateTodo(r.Context(), tx, todoID, payload, a.username(r))
	})
}

func (a *App) handleCompleteTodo(w http.ResponseWriter, r *http.Request) {
	todoID, err := pathID(r)
	if err != nil {
		writeError(w, err)
		return
	}
	a.runWrite(w, r, http.StatusOK, func(tx *sqlTx) (any, error) {
		payload, err := readBodyOptional(r)
		if err != nil {
			return nil, err
		}
		return completeTodo(r.Context(), tx, todoID, payload, a.username(r))
	})
}

func (a *App) handlePostponeTodo(w http.ResponseWriter, r *http.Request) {
	todoID, err := pathID(r)
	if err != nil {
		writeError(w, err)
		return
	}
	a.runWrite(w, r, http.StatusOK, func(tx *sqlTx) (any, error) {
		payload, err := readBodyOptional(r)
		if err != nil {
			return nil, err
		}
		return postponeTodo(r.Context(), tx, todoID, payload, a.username(r))
	})
}

func (a *App) handleShelveTodo(w http.ResponseWriter, r *http.Request) {
	todoID, err := pathID(r)
	if err != nil {
		writeError(w, err)
		return
	}
	a.runWrite(w, r, http.StatusOK, func(tx *sqlTx) (any, error) {
		return shelveTodo(r.Context(), tx, todoID, a.username(r))
	})
}

func (a *App) handleUnshelveTodo(w http.ResponseWriter, r *http.Request) {
	todoID, err := pathID(r)
	if err != nil {
		writeError(w, err)
		return
	}
	a.runWrite(w, r, http.StatusOK, func(tx *sqlTx) (any, error) {
		payload, err := readBodyOptional(r)
		if err != nil {
			return nil, err
		}
		return unshelveTodo(r.Context(), tx, todoID, payload, a.username(r))
	})
}

func (a *App) handleDeleteTodo(w http.ResponseWriter, r *http.Request) {
	todoID, err := pathID(r)
	if err != nil {
		writeError(w, err)
		return
	}
	a.runWrite(w, r, http.StatusOK, func(tx *sqlTx) (any, error) {
		return deleteTodo(r.Context(), tx, todoID, a.username(r))
	})
}

// ---------------- 课题讨论 ----------------

func (a *App) handleListTopics(w http.ResponseWriter, r *http.Request) {
	rows, err := listTopics(r.Context(), a.store.DB(),
		r.URL.Query().Get("status"), r.URL.Query().Get("q"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rows)
}

func (a *App) handleTopicStats(w http.ResponseWriter, r *http.Request) {
	payload, err := topicStats(r.Context(), a.store.DB())
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, payload)
}

func (a *App) handleGetTopic(w http.ResponseWriter, r *http.Request) {
	topicID, err := pathID(r)
	if err != nil {
		writeError(w, err)
		return
	}
	row, err := getTopic(r.Context(), a.store.DB(), topicID)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, row)
}

func (a *App) handleCreateTopic(w http.ResponseWriter, r *http.Request) {
	a.runWrite(w, r, http.StatusCreated, func(tx *sqlTx) (any, error) {
		payload, err := readBody(r)
		if err != nil {
			return nil, err
		}
		return createTopic(r.Context(), tx, payload, a.username(r))
	})
}

func (a *App) handleUpdateTopic(w http.ResponseWriter, r *http.Request) {
	topicID, err := pathID(r)
	if err != nil {
		writeError(w, err)
		return
	}
	a.runWrite(w, r, http.StatusOK, func(tx *sqlTx) (any, error) {
		payload, err := readBody(r)
		if err != nil {
			return nil, err
		}
		return updateTopic(r.Context(), tx, topicID, payload, a.username(r))
	})
}

func (a *App) handleDeleteTopic(w http.ResponseWriter, r *http.Request) {
	topicID, err := pathID(r)
	if err != nil {
		writeError(w, err)
		return
	}
	a.runWrite(w, r, http.StatusOK, func(tx *sqlTx) (any, error) {
		return deleteTopic(r.Context(), tx, topicID, a.username(r))
	})
}

func (a *App) handleListDiscussions(w http.ResponseWriter, r *http.Request) {
	topicID, err := pathID(r)
	if err != nil {
		writeError(w, err)
		return
	}
	rows, err := listDiscussions(r.Context(), a.store.DB(), topicID, r.URL.Query().Get("q"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rows)
}

func (a *App) handleCreateDiscussion(w http.ResponseWriter, r *http.Request) {
	topicID, err := pathID(r)
	if err != nil {
		writeError(w, err)
		return
	}
	a.runWrite(w, r, http.StatusCreated, func(tx *sqlTx) (any, error) {
		payload, err := readBody(r)
		if err != nil {
			return nil, err
		}
		return createDiscussion(r.Context(), tx, topicID, payload, a.username(r))
	})
}

func (a *App) handleUpdateDiscussion(w http.ResponseWriter, r *http.Request) {
	discussionID, err := pathID(r)
	if err != nil {
		writeError(w, err)
		return
	}
	a.runWrite(w, r, http.StatusOK, func(tx *sqlTx) (any, error) {
		payload, err := readBody(r)
		if err != nil {
			return nil, err
		}
		return updateDiscussion(r.Context(), tx, discussionID, payload, a.username(r))
	})
}

func (a *App) handleDeleteDiscussion(w http.ResponseWriter, r *http.Request) {
	discussionID, err := pathID(r)
	if err != nil {
		writeError(w, err)
		return
	}
	a.runWrite(w, r, http.StatusOK, func(tx *sqlTx) (any, error) {
		return deleteDiscussion(r.Context(), tx, discussionID, a.username(r))
	})
}
